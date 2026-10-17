package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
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
	zerolog.TimeFieldFormat = time.RFC3339Nano
	log.Logger = zerolog.New(os.Stdout).With().Timestamp().Logger()

	cfg, err := config.Load()
	if err != nil {
		log.Fatal().Err(err).Str("cause_origin", diagnostics.Location(err)).Msg("invalid configuration")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal().Err(err).Str("cause_origin", diagnostics.Location(err)).Msg("database startup failed")
	}
	defer db.Close()

	objectStorage := storage.New(
		cfg.S3Endpoint, cfg.S3PublicEndpoint, cfg.S3Region, cfg.S3Bucket, cfg.S3AccessKeyID,
		cfg.S3SecretAccessKey, cfg.S3UsePathStyle, cfg.PresignLifetime,
	)
	jobQueue := queue.New(cfg.RedisAddress)
	defer jobQueue.Close()

	authService := auth.NewService(auth.NewPostgresStore(db), cfg.SessionLifetime)
	documentService := documents.NewService(
		documents.NewPostgresStore(db), objectStorage, jobQueue, cfg.MaximumUploadBytes,
	)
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
	dispatcher := queue.NewDispatcher(cfg.RedisAddress, cfg.WorkerURL, cfg.WorkerServiceToken)
	if err := dispatcher.Start(); err != nil {
		log.Fatal().Err(err).Str("cause_origin", diagnostics.Location(err)).Msg("job dispatcher startup failed")
	}
	defer dispatcher.Shutdown()

	router := httpapi.NewRouter(
		db,
		authService,
		httpapi.NewAuthHandler(authService, cfg.CookieSecure),
		httpapi.NewDocumentHandler(documentService, jobService, lineRecovery),
		httpapi.NewPersonHandler(personService),
		httpapi.NewAdminJobHandler(jobService),
		httpapi.NewInternalJobHandler(jobService),
		cfg.InternalServiceToken,
	)
	server := &http.Server{
		Addr: cfg.Address, Handler: router, ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 2 * time.Minute,
	}

	go func() {
		log.Info().Str("configuration", cfg.String()).Msg("Archive Lens API listening")
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal().Err(err).Str("cause_origin", diagnostics.Location(diagnostics.At(err))).Msg("HTTP server stopped unexpectedly")
		}
	}()

	<-ctx.Done()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Error().Err(err).Str("cause_origin", diagnostics.Location(diagnostics.At(err))).Msg("graceful shutdown failed")
	}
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
			log.Error().Str("cause_origin", diagnostics.Location(err)).Msg("line OCR draft processing failed")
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

func reconcileJobs(ctx context.Context, service *jobs.Service, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := service.Reconcile(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Error().Err(err).Str("cause_origin", diagnostics.Location(err)).Msg("job reconciliation failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
