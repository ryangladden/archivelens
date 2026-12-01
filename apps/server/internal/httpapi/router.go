package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type RouterOption func(*routerOptions)

type routerOptions struct {
	taxonomySearch   *TaxonomySearchHandler
	discoveryQueryV1 *DiscoveryQueryV1Handler
	staticWebDir     string
}

func WithTaxonomySearch(handler *TaxonomySearchHandler) RouterOption {
	return func(options *routerOptions) { options.taxonomySearch = handler }
}

func WithDiscoveryQueryV1(handler *DiscoveryQueryV1Handler) RouterOption {
	return func(options *routerOptions) { options.discoveryQueryV1 = handler }
}

func WithStaticWeb(dir string) RouterOption {
	return func(options *routerOptions) { options.staticWebDir = dir }
}

func NewRouter(
	db *pgxpool.Pool,
	authService *auth.Service,
	authHandler *AuthHandler,
	documentHandler *DocumentHandler,
	personHandler *PersonHandler,
	adminJobHandler *AdminJobHandler,
	internalJobHandler *InternalJobHandler,
	internalToken string,
	discoveryPreview *DiscoveryHandler,
	optionalDiscovery ...RouterOption,
) *gin.Engine {
	var options routerOptions
	for _, apply := range optionalDiscovery {
		if apply != nil {
			apply(&options)
		}
	}
	taxonomySearch := options.taxonomySearch
	discoveryQueryV1 := options.discoveryQueryV1
	router := gin.New()
	router.Use(RequestID())
	router.Use(RequestOutcome())
	router.Use(safeRecovery())
	if options.staticWebDir != "" {
		router.NoRoute(staticWebHandler(options.staticWebDir))
	}
	router.GET("/health/live", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	router.GET("/health/ready", func(c *gin.Context) {
		if err := db.Ping(c.Request.Context()); err != nil {
			serverErrorEvent(c, http.StatusServiceUnavailable, "database_unavailable", diagnostics.At(err)).Msg("readiness check failed")
			setOutcomeCode(c, "database_unavailable")
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})

	api := router.Group("/api/v1")
	api.GET("/auth/setup", authHandler.Setup)
	api.POST("/auth/register", authHandler.Register)
	api.POST("/auth/login", authHandler.Login)
	api.DELETE("/auth/logout", authHandler.Logout)
	authenticated := api.Group("")
	authenticated.Use(Authentication(authService))
	authenticated.GET("/users/me", authHandler.Me)
	authenticated.POST("/users/me/password", authHandler.ChangePassword)
	protected := authenticated.Group("")
	protected.Use(RequirePasswordResetCompleted())
	admin := protected.Group("/admin")
	admin.Use(RequireAdmin())
	admin.GET("/users", authHandler.ListUsers)
	admin.POST("/users", authHandler.CreateUser)
	admin.DELETE("/users/:user_id", authHandler.DeleteUser)
	admin.GET("/jobs", adminJobHandler.List)
	admin.POST("/jobs/retry", adminJobHandler.RetryAll)
	admin.POST("/jobs/:job_id/retry", adminJobHandler.Retry)
	protected.POST("/search", documentHandler.Search)
	if discoveryQueryV1 != nil {
		protected.GET("/discovery/query/options", discoveryQueryV1.Options)
		protected.POST("/discovery/query", discoveryQueryV1.Search)
		if discoveryQueryV1.AssistedEntryEnabled() {
			protected.POST("/discovery/query/suggestions", discoveryQueryV1.Suggestions)
		}
	}
	if taxonomySearch != nil {
		protected.GET("/discovery/taxonomy-search/options", taxonomySearch.Options)
		protected.POST("/discovery/taxonomy-search", taxonomySearch.Search)
	}
	if discoveryPreview != nil {
		protected.GET("/discovery/status", discoveryPreview.Status)
		if discoveryPreview.PersonSearchEnabled() {
			protected.POST("/discovery/person-search", discoveryPreview.PersonSearch)
		}
		if discoveryPreview.PlanDiagnosticsEnabled() {
			protected.POST("/discovery/plan-diagnostics", discoveryPreview.PlanDiagnostics)
		}
		protected.GET("/discovery/taxonomies", discoveryPreview.TaxonomyOptions)
		protected.POST("/discovery/interpret", discoveryPreview.Interpret)
		protected.POST("/discovery/review-date", discoveryPreview.ReviewDate)
		protected.POST("/discovery/review-date-bounds", discoveryPreview.ReviewDateBounds)
		protected.POST("/discovery/review-criteria", discoveryPreview.ReviewCriteria)
		protected.POST("/discovery/review-person", discoveryPreview.ReviewPerson)
		protected.POST("/discovery/review-taxonomy", discoveryPreview.ReviewTaxonomy)
		protected.POST("/discovery/review-relationship", discoveryPreview.ReviewRelationship)
		protected.POST("/discovery/review-medium", discoveryPreview.ReviewMedium)
		protected.POST("/discovery/assemble-review", discoveryPreview.AssembleReview)
		protected.POST("/discovery/reviews", discoveryPreview.SaveAssembly)
		protected.GET("/discovery/reviews", discoveryPreview.ListAssemblies)
		protected.GET("/discovery/reviews/:id", discoveryPreview.OpenAssembly)
		protected.DELETE("/discovery/reviews/:id", discoveryPreview.DeleteAssembly)
	}
	protected.GET("/documents", documentHandler.List)
	protected.POST("/documents", documentHandler.Create)
	protected.GET("/documents/:document_id", documentHandler.Get)
	protected.PATCH("/documents/:document_id", documentHandler.UpdateMetadata)
	protected.POST("/documents/:document_id/upload", documentHandler.PrepareUpload)
	protected.POST("/documents/:document_id/upload-failure-report", documentHandler.ReportUploadFailure)
	protected.POST("/documents/:document_id/upload-complete", documentHandler.CompleteUpload)
	protected.GET("/documents/:document_id/processing", documentHandler.Processing)
	protected.GET("/documents/:document_id/classifications", documentHandler.Classifications)
	protected.POST("/documents/:document_id/reclassify", documentHandler.Reclassify)
	protected.GET("/documents/:document_id/transcription", documentHandler.Transcription)
	protected.POST("/documents/:document_id/retranscribe", documentHandler.Retranscribe)
	protected.GET("/documents/:document_id/suggestions", documentHandler.Suggestions)
	protected.POST("/documents/:document_id/suggestions", documentHandler.ProposeSuggestion)
	protected.POST("/documents/:document_id/text-edits", documentHandler.UpdateSpanText)
	protected.POST("/documents/:document_id/recovered-lines/preview", documentHandler.PreviewRecoveredLine)
	protected.GET("/documents/:document_id/recovered-lines/drafts", documentHandler.ListRecoveredLineDrafts)
	protected.DELETE("/documents/:document_id/recovered-lines/drafts/:draft_id", documentHandler.DeleteRecoveredLineDraft)
	protected.POST("/documents/:document_id/recovered-lines", documentHandler.ConfirmRecoveredLine)
	protected.PATCH("/documents/:document_id/suggestions/:suggestion_id", documentHandler.ReviewSuggestion)
	protected.GET("/documents/:document_id/pages", documentHandler.Pages)
	protected.GET("/documents/:document_id/:kind", documentHandler.Artifact)
	protected.GET("/persons", personHandler.List)
	protected.POST("/persons", personHandler.Create)
	protected.GET("/persons/:person_id", personHandler.Get)
	protected.PATCH("/persons/:person_id", personHandler.Update)
	protected.PUT("/persons/:person_id/self", personHandler.SetSelf)
	protected.DELETE("/persons/:person_id/self", personHandler.ClearSelf)
	protected.PUT("/persons/:person_id/relationship-to-you", personHandler.SetRelationshipToYou)
	protected.DELETE("/persons/:person_id", personHandler.Delete)
	protected.POST("/persons/:person_id/portrait-upload", personHandler.PreparePortrait)
	protected.POST("/persons/:person_id/portrait-upload-failure-report", personHandler.ReportPortraitFailure)
	protected.DELETE("/persons/:person_id/portrait-upload", personHandler.CancelPortrait)
	protected.POST("/persons/:person_id/portrait-upload-complete", personHandler.CompletePortrait)
	protected.GET("/persons/:person_id/portrait", personHandler.Portrait)
	protected.GET("/persons/:person_id/documents", personHandler.ListDocuments)
	protected.GET("/persons/:person_id/relationships", personHandler.ListRelationships)
	protected.POST("/persons/:person_id/relationships", personHandler.CreateRelationship)
	protected.DELETE("/persons/:person_id/relationships/:relationship_id", personHandler.DeleteRelationship)
	protected.PUT("/persons/:person_id/documents/:document_id", personHandler.AssociateDocument)
	protected.DELETE("/persons/:person_id/documents/:document_id", personHandler.RemoveDocument)

	internal := router.Group("/internal/v1")
	internal.Use(InternalAuthentication(internalToken))
	internal.POST("/ollama-admission/:action", internalJobHandler.OllamaAdmission)
	internal.GET("/jobs/:job_id", internalJobHandler.Get)
	internal.GET("/jobs/:job_id/input", internalJobHandler.ProcessingInput)
	internal.GET("/jobs/:job_id/classification-input", internalJobHandler.ClassificationInput)
	internal.GET("/jobs/:job_id/embedding-input", internalJobHandler.EmbeddingInput)
	internal.PATCH("/jobs/:job_id", internalJobHandler.UpdateState)
	internal.POST("/jobs/:job_id/heartbeat", internalJobHandler.Heartbeat)
	internal.POST("/jobs/:job_id/artifact-outputs", internalJobHandler.PrepareArtifactOutputs)
	internal.POST("/documents/:document_id/artifacts", internalJobHandler.RecordArtifacts)
	internal.POST("/documents/:document_id/processing-complete", internalJobHandler.CompleteProcessing)
	internal.POST("/documents/:document_id/transcription", internalJobHandler.RecordTranscription)
	internal.POST("/documents/:document_id/normalization", internalJobHandler.RecordNormalization)
	internal.POST("/documents/:document_id/segmentation", internalJobHandler.RecordSegmentation)
	internal.POST("/documents/:document_id/classification", internalJobHandler.RecordClassification)
	internal.POST("/documents/:document_id/embeddings", internalJobHandler.RecordEmbeddings)
	return router
}
