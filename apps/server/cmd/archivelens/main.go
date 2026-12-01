package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
	"github.com/ryangladden/archivelens/apps/server/internal/httpapi"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
	"github.com/ryangladden/archivelens/apps/server/internal/persons"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/config"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/database"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/queue"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/storage"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--healthcheck" {
		client := &http.Client{Timeout: 3 * time.Second}
		response, err := client.Get("http://127.0.0.1:8080/health/ready")
		if err != nil {
			os.Exit(1)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		return
	}
	zerolog.TimeFieldFormat = time.RFC3339Nano
	level, levelErr := diagnostics.ParseLogLevel(os.Getenv("ARCHIVELENS_LOG_LEVEL"))
	log.Logger = zerolog.New(os.Stdout).With().Timestamp().Logger()
	if levelErr != nil {
		log.Fatal().Msg("invalid ARCHIVELENS_LOG_LEVEL (expected ERROR, WARNING, INFO, or DEBUG)")
	}
	log.Logger = log.Logger.Level(level)
	log.Info().Str("event", "log_level_configured").Str("log_level", level.String()).Msg("logging configured")
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "--init-db":
			url := os.Getenv("DATABASE_URL")
			if url == "" {
				log.Fatal().Msg("DATABASE_URL is required for database initialization")
			}
			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			if err := database.Migrate(ctx, url); err != nil {
				migrationFailureEvent(log.Fatal(), err).Msg("database initialization failed; inspect schema before retry")
			}
			log.Info().Msg("database migration state verified")
			return
		case "--init-storage":
			endpoint, bucket, key, secret := os.Getenv("S3_ENDPOINT"), os.Getenv("S3_BUCKET"), os.Getenv("S3_ADMIN_ACCESS_KEY_ID"), os.Getenv("S3_ADMIN_SECRET_ACCESS_KEY")
			if endpoint == "" || bucket == "" || key == "" || secret == "" {
				log.Fatal().Msg("storage initialization configuration is incomplete")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			region := os.Getenv("S3_REGION")
			if region == "" {
				region = "us-east-1"
			}
			if err := storage.InitializeBucket(ctx, storage.NewBucketInitializer(endpoint, region, key, secret), bucket); err != nil {
				logBucketInitFailure(err)
			}
			log.Info().Msg("bucket initialization verified; CORS unchanged")
			return
		}
	}

	cfg, err := config.Load()
	if err != nil {
		safeFailureEvent(log.Fatal(), err).Msg("invalid configuration")
	}
	taxonomy, err := jobs.LoadClassificationTaxonomy("")
	if err != nil {
		safeFailureEvent(log.Fatal(), diagnostics.At(err)).Msg("invalid classification taxonomy configuration")
	}
	jobs.SetActiveClassificationTaxonomy(taxonomy)
	webDir := os.Getenv("WEB_STATIC_DIR")
	if webDir != "" {
		if info, err := os.Stat(filepath.Join(webDir, "index.html")); err != nil || !info.Mode().IsRegular() {
			log.Fatal().Msg("static web entrypoint unavailable")
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	// Image-only Compose opts into self-initialization. Development Compose
	// retains its existing explicit migration and RustFS setup contract.
	autoInit := os.Getenv("ARCHIVELENS_AUTO_INIT")
	if autoInit != "" && autoInit != "false" && autoInit != "true" {
		log.Fatal().Msg("ARCHIVELENS_AUTO_INIT must be true or false")
	}
	if autoInit == "true" {
		if err := database.Migrate(ctx, cfg.DatabaseURL); err != nil {
			migrationFailureEvent(log.Fatal(), err).Msg("database initialization failed; inspect schema before retry")
		}
		adminKey, adminSecret := os.Getenv("S3_ADMIN_ACCESS_KEY_ID"), os.Getenv("S3_ADMIN_SECRET_ACCESS_KEY")
		if adminKey == "" || adminSecret == "" {
			log.Fatal().Msg("S3_ADMIN_ACCESS_KEY_ID and S3_ADMIN_SECRET_ACCESS_KEY are required")
		}
		storageCtx, storageCancel := context.WithTimeout(ctx, 90*time.Second)
		defer storageCancel()
		if err := storage.InitializeBucket(storageCtx, storage.NewBucketInitializer(cfg.S3Endpoint, cfg.S3Region, adminKey, adminSecret), cfg.S3Bucket); err != nil {
			logBucketInitFailure(err)
		}
	}
	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		safeFailureEvent(log.Fatal(), err).Msg("database startup failed")
	}
	defer db.Close()

	objectStorage := storage.New(
		cfg.S3Endpoint, cfg.S3PublicEndpoint, cfg.S3Region, cfg.S3Bucket, cfg.S3AccessKeyID,
		cfg.S3SecretAccessKey, cfg.S3UsePathStyle, cfg.PresignLifetime,
	)
	jobQueue := queue.New(cfg.RedisAddress)
	defer jobQueue.Close()
	ollamaAdmission := queue.NewOllamaAdmission(cfg.RedisAddress)
	defer ollamaAdmission.Close()

	authService := auth.NewService(auth.NewPostgresStore(db), cfg.SessionLifetime)
	documentService := documents.NewService(
		documents.NewPostgresStore(db), objectStorage, jobQueue, cfg.MaximumUploadBytes,
	)
	queryEmbedder := documents.NewWorkerQueryEmbedder(cfg.WorkerURL, cfg.WorkerServiceToken)
	documentService.SetQueryEmbedder(queryEmbedder)
	personService := persons.NewService(
		persons.NewPostgresStore(db), objectStorage,
		persons.NewWorkerValidator(cfg.WorkerURL, cfg.WorkerServiceToken), cfg.MaximumUploadBytes,
	)
	jobService := jobs.NewService(jobs.NewPostgresStore(db), objectStorage, jobQueue)
	lineRecovery := jobs.NewLineRecoveryService(
		jobs.NewPostgresStore(db), objectStorage,
		jobs.NewWorkerLineOCR(cfg.WorkerURL, cfg.WorkerServiceToken), jobQueue,
	)
	go processLineOCRDrafts(ctx, lineRecovery)
	go reconcileJobs(ctx, jobService, cfg.JobReconcileInterval)
	if cfg.DiscoveryWindowCleanup {
		if err := discovery.VerifyWindowCleanupSchema(ctx, db); err != nil {
			safeFailureEvent(log.Fatal(), err).Str("event", "operational_failure").Str("operation", "verify_discovery_window_cleanup").Str("sql_state", database.SafeSQLState(err)).Msg("Discovery window cleanup startup failed")
		}
		go func() {
			purger := discovery.PostgresAutomaticWindows{DB: db} // cleanup never needs the cursor HMAC key
			err := discovery.RunWindowCleanup(ctx, purger, cfg.DiscoveryWindowCleanupInterval, func(err error) {
				safeFailureEvent(log.Error(), err).Str("event", "operational_failure").Str("operation", "purge_discovery_windows").Str("sql_state", database.SafeSQLState(err)).Msg("Discovery window cleanup failed")
			})
			if err != nil && ctx.Err() == nil {
				safeFailureEvent(log.Error(), err).Str("event", "operational_failure").Str("operation", "run_discovery_window_cleanup").Str("sql_state", database.SafeSQLState(err)).Msg("Discovery window cleanup stopped")
			}
		}()
	}
	dispatcher := queue.NewDispatcher(cfg.RedisAddress, cfg.WorkerURL, cfg.WorkerServiceToken)
	if err := dispatcher.Start(); err != nil {
		safeFailureEvent(log.Fatal(), err).Msg("job dispatcher startup failed")
	}
	defer dispatcher.Shutdown()

	var discoveryPreview *httpapi.DiscoveryHandler
	if cfg.DiscoveryPreview {
		service := discovery.Service{
			Parser:  discovery.NewWorkerParser(cfg.WorkerURL, cfg.WorkerServiceToken),
			Persons: discovery.PostgresPersons{DB: db},
			Drafts:  discovery.PostgresAssemblyDrafts{DB: db},
		}
		discoveryPreview = httpapi.NewDiscoveryHandler(service)
		if cfg.DiscoveryPersonSearch {
			discoveryPreview.EnablePersonSearch(discovery.PostgresPersonFirstPage{DB: db})
		}
		if cfg.DiscoveryDiagnostics {
			discoveryPreview.EnablePlanDiagnostics(service, discovery.PostgresAutomaticPeople{DB: db})
		}
	}
	var taxonomySearch *httpapi.TaxonomySearchHandler
	var discoveryQueryV1 *httpapi.DiscoveryQueryV1Handler
	if cfg.DiscoveryQueryV1Enabled {
		var err error
		discoveryQueryV1, err = httpapi.NewDiscoveryQueryV1Handler(db, cfg.DiscoveryQueryV1Policy, queryEmbedder)
		if err != nil {
			safeFailureEvent(log.Fatal(), diagnostics.At(err)).Msg("Discovery query v1 taxonomy startup check failed")
		}
		if cfg.DiscoveryAssistedCriteriaAlphaEnabled {
			discoveryQueryV1.EnableAssistedEntry(discoveryquery.NewAssistedWorkerParser(cfg.WorkerURL, cfg.WorkerServiceToken))
		}
	}
	if cfg.DiscoveryTaxonomySearch {
		if _, err := db.Exec(ctx, `SELECT taxonomy_mapping_format,taxonomy_mapping_sealed FROM discovery_result_windows LIMIT 0`); err != nil {
			safeFailureEvent(log.Fatal(), diagnostics.At(err)).Msg("Discovery taxonomy schema preflight failed")
		}
		if _, err := db.Exec(ctx, `SELECT classified_rank_fingerprint FROM discovery_result_window_items LIMIT 0`); err != nil {
			safeFailureEvent(log.Fatal(), diagnostics.At(err)).Msg("Discovery taxonomy rank schema preflight failed")
		}
		taxonomySearch = httpapi.NewTaxonomySearchHandler(discovery.PostgresAutomaticWindows{DB: db, FingerprintKey: cfg.DiscoveryFingerprintKey, MappingKey: cfg.DiscoveryMappingKey})
	}
	internalJobHandler := httpapi.NewInternalJobHandler(jobService)
	internalJobHandler.SetOllamaAdmission(ollamaAdmission)
	router := httpapi.NewRouter(
		db,
		authService,
		httpapi.NewAuthHandler(authService, cfg.CookieSecure),
		httpapi.NewDocumentHandler(documentService, jobService, lineRecovery),
		httpapi.NewPersonHandler(personService),
		httpapi.NewAdminJobHandler(jobService),
		internalJobHandler,
		cfg.InternalServiceToken,
		discoveryPreview,
		httpapi.WithTaxonomySearch(taxonomySearch),
		httpapi.WithDiscoveryQueryV1(discoveryQueryV1),
		httpapi.WithStaticWeb(webDir),
	)
	server := &http.Server{
		Addr: cfg.Address, Handler: router, ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 2 * time.Minute,
	}

	go func() {
		log.Info().Str("configuration", cfg.String()).Msg("Archive Lens API listening")
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			safeFailureEvent(log.Fatal(), diagnostics.At(err)).Msg("HTTP server stopped unexpectedly")
		}
	}()

	<-ctx.Done()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		safeFailureEvent(log.Error(), diagnostics.At(err)).Msg("graceful shutdown failed")
	}
}

func logBucketInitFailure(err error) {
	operation, status, code := storage.BucketInitDetails(err)
	event := safeFailureEvent(log.Fatal(), diagnostics.At(err))
	if operation != "" {
		event.Str("storage_operation", operation)
	}
	if status != 0 {
		event.Int("s3_http_status", status)
	}
	if code != "" {
		event.Str("s3_error_code", code)
	}
	event.Msg("storage initialization failed; check bucket-admin credentials, endpoint and bucket permissions")
}

func safeFailureEvent(event *zerolog.Event, err error) *zerolog.Event {
	return event.
		Str("cause_origin", diagnostics.Location(err)).
		Str("cause_type", diagnostics.CauseType(err))
}

func processLineOCRDrafts(ctx context.Context, service *jobs.LineRecoveryService) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		processed, err := service.ProcessNextDraft(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			logLineOCRFailure(log.Error(), err)
		}
		if processed {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func logLineOCRFailure(event *zerolog.Event, err error) {
	event = safeFailureEvent(event, err).Str("event", "operational_failure").Str("operation", "process_line_ocr_draft").Str("sql_state", database.SafeSQLState(err))
	var persistenceErr *jobs.LineDraftPersistenceError
	if errors.As(err, &persistenceErr) {
		event = event.Str("draft_id", persistenceErr.DraftID.String()).Str("attempt_id", persistenceErr.AttemptID.String())
	}
	event.Msg("line OCR draft processing failed")
}

func reconcileJobs(ctx context.Context, service *jobs.Service, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := service.Reconcile(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logReconciliationFailure(log.Logger, err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func migrationFailureEvent(event *zerolog.Event, err error) *zerolog.Event {
	event = safeFailureEvent(event, err).Str("event", "operational_failure")
	var failure *database.MigrationFailure
	if errors.As(err, &failure) {
		event = event.Str("operation", failure.Operation).Str("db_category", failure.Category).Str("sql_state", database.SafeSQLState(err))
		if failure.Version > 0 {
			event = event.Int("migration_version", failure.Version)
		}
	} else {
		event = event.Str("operation", "check_migrations").Str("db_category", "unknown")
	}
	return event
}

func logReconciliationFailure(logger zerolog.Logger, err error) {
	var dispatchErr *jobs.QueueDispatchError
	if errors.As(err, &dispatchErr) && len(dispatchErr.FailedAttempts) > 0 {
		for _, failed := range dispatchErr.FailedAttempts {
			cause := failed.Cause
			if cause == nil {
				cause = err
			} // compatibility for older aggregate errors
			event := safeFailureEvent(logger.Error(), cause).
				Str("event", "operational_failure").Str("code", "queue_unavailable").
				Str("operation", "reconcile_enqueue").Str("dispatch_state", "durable_pending").
				Bool("retryable", true).Str("queue_category", diagnostics.QueueCategory(cause)).
				Str("job_id", failed.JobID.String()).Str("attempt_id", failed.AttemptID.String()).
				Int("failed_attempt_count", len(dispatchErr.FailedAttempts))
			if failed.DocumentID != uuid.Nil {
				event = event.Str("document_id", failed.DocumentID.String())
			}
			event.Msg("job reconciliation dispatch failed")
		}
		return
	}
	event := safeFailureEvent(logger.Error(), err).Str("event", "operational_failure")
	var dbErr *jobs.ReconciliationDatabaseError
	if errors.As(err, &dbErr) {
		event.Str("operation", dbErr.Operation).Str("db_category", "database_unavailable").Str("sql_state", database.SafeSQLState(err)).Msg("job reconciliation database failed")
		return
	}
	event = event.Str("operation", "reconcile_jobs")
	if errors.As(err, &dispatchErr) {
		event = event.Str("job_id", dispatchErr.JobID.String()).Str("attempt_id", dispatchErr.AttemptID.String()).Str("dispatch_state", "durable_pending").Bool("retryable", true).Str("queue_category", diagnostics.QueueCategory(err))
		if dispatchErr.DocumentID != uuid.Nil {
			event = event.Str("document_id", dispatchErr.DocumentID.String())
		}
	}
	event.Msg("job reconciliation failed")
}
