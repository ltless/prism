package api

import (
	"context"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"

	aiSvcPkg "github.com/ltless/prism/internal/ai"
	configH "github.com/ltless/prism/internal/api/config"
	folderH "github.com/ltless/prism/internal/api/folders"
	mediaH "github.com/ltless/prism/internal/api/media"
	systemH "github.com/ltless/prism/internal/api/system"
	userH "github.com/ltless/prism/internal/api/users"
	"github.com/ltless/prism/internal/audit"
	"github.com/ltless/prism/internal/auth"
	"github.com/ltless/prism/internal/config"
	"github.com/ltless/prism/internal/db"
	mediaS "github.com/ltless/prism/internal/media"
	"github.com/ltless/prism/internal/metrics"
	appmw "github.com/ltless/prism/internal/middleware"
	"github.com/ltless/prism/internal/vault"
)

// Runtime bundles the HTTP server with background hooks that need the wired
// media handler (e.g. the periodic processing-recovery sweep).
type Runtime struct {
	Echo         *echo.Echo
	mediaHandler *mediaH.Handler
	closeAI      func()
}

func (r *Runtime) Close() {
	if r.closeAI != nil {
		r.closeAI()
	}
}

// RequeuePendingMedia schedules re-processing of media rows left pending or
// interrupted by a previous process run.
func (r *Runtime) RequeuePendingMedia(ctx context.Context) (int, error) {
	return r.mediaHandler.RequeuePendingProcessing(ctx)
}

// RunTrashRetention purges trashed media older than the retention window for
// every user.
func (r *Runtime) RunTrashRetention(ctx context.Context) (int, error) {
	return r.mediaHandler.RunTrashRetention(ctx)
}

func New(global *db.GlobalDB, tenantPool *db.TenantPool, jwt *auth.JWTManager, cfg *config.Config, masterKey *mediaS.MasterKey) *Runtime {
	e := echo.New()

	// Only trust X-Forwarded-For when explicitly behind a known proxy.
	// Otherwise force the socket peer address — Echo's default RealIP() reads
	// the XFF header, which would let attackers rotate it to bypass rate limits.
	if cfg.TrustProxy {
		e.IPExtractor = echo.ExtractIPFromXFFHeader()
	} else {
		e.IPExtractor = echo.ExtractIPDirect()
	}

	e.Use(appmw.RequestID())
	e.Use(appmw.QuietLogger())
	e.Use(echomw.Recover())
	e.Use(appmw.CORS(cfg.CORSOrigin))
	e.Use(metrics.Default.Middleware)

	// Uploads POST one request per file, so the limit must be configurable
	// (UPLOAD_RATE_LIMIT) for large imports. Defaults stay conservative.
	rl := appmw.NewRateLimiter(cfg.UploadRateLimit, time.Minute)
	// Reads are cheap and high-frequency; the budget exists to bound writes.
	// transcode-status is polled every 2-3s per pending upload/card, which by
	// itself can consume the whole per-minute allowance for a batch of videos.
	rl.SkipMethodPath(http.MethodGet, "/api/v1/media")
	rl.SkipMethodPath(http.MethodGet, "/api/v1/media/dashboard")
	rl.SkipMethodPath(http.MethodGet, "/api/v1/media/search")
	rl.SkipMethodPath(http.MethodGet, "/api/v1/media/duplicates")
	rl.SkipMethodPath(http.MethodGet, "/api/v1/media/count/tagged")
	rl.SkipMethodPath(http.MethodGet, "/api/v1/media/count/scored")
	rl.SkipMethodPath(http.MethodGet, "/api/v1/media/ai/status")
	rl.SkipMethodPath(http.MethodPost, "/api/v1/media/batch/transcode-status")
	rl.SkipPath("/api/v1/media/files/*")
	rl.SkipMethodPath(http.MethodGet, "/api/v1/people")
	rl.SkipMethodPath(http.MethodGet, "/api/v1/people/:id")
	rl.SkipMethodPath(http.MethodGet, "/api/v1/people/:id/merge-candidates")
	rl.SkipMethodPath(http.MethodGet, "/api/v1/people/faces/:faceId/crop")

	authSvc := auth.NewService(global.DB, jwt, cfg.InviteCode, cfg.RequireInvite)
	authSvc.SetClaimsValidator()
	vaultMgr := vault.NewManager(cfg.JWTSecret)
	auditRec := audit.NewRecorder(tenantPool)
	authH := auth.NewHandler(authSvc, vaultMgr, auditRec)

	mediaStorage := mediaS.NewStorage(cfg.StoragePath, masterKey)
	mediaSvc := mediaH.NewService(tenantPool, configH.NewService(global))
	mediaSvc.SetGlobalDB(global)
	aiSvc := aiSvcPkg.NewService(aiSvcPkg.DefaultConfig(), tenantPool, global.DB, mediaStorage)
	aiSvc.Start()
	mediaSvc.SetSemanticSearcher(aiSvc)
	mediaSvc.SetAIQueue(aiSvc)
	mediaHandler := mediaH.NewHandler(mediaSvc, mediaStorage, cfg.NukeToken, vaultMgr, auditRec, cfg.MediaProcessingConcurrency)

	folderSvc := folderH.NewService(tenantPool)
	folderHandler := folderH.NewHandler(folderSvc)

	systemSvc := systemH.NewService(tenantPool)
	systemHandler := systemH.NewHandler(systemSvc)
	metricsHandler := metrics.Default.Handler

	api := e.Group("/api/v1")

	// Unauthenticated health check.
	api.GET("/health", systemHandler.Health)

	// Stricter rate limit on auth endpoints to slow brute force.
	authRL := appmw.NewRateLimiter(10, time.Minute)
	// Registration is open when REQUIRE_INVITE=false, so give it its own much
	// tighter per-IP budget (default 5 / 15 min) to prevent account-spray
	// bursts without throttling normal login traffic.
	registerRL := appmw.NewRateLimiter(cfg.RegisterRateLimit, 15*time.Minute)
	authG := api.Group("/auth")
	authG.Use(authRL.Middleware())
	authG.GET("/registration-config", authH.RegistrationConfig)
	authG.POST("/login", authH.Login)
	authG.POST("/register", authH.Register, registerRL.Middleware())
	authG.POST("/logout", authH.Logout)

	protected := api.Group("")
	protected.Use(jwt.Middleware)
	// Apply the main rate limiter after JWT so it can budget per authenticated
	// user rather than per IP address (same-NAT users no longer share a quota).
	protected.Use(rl.Middleware())
	protected.GET("/auth/me", authH.Me)
	protected.POST("/auth/change-password", authH.ChangePassword)

	mediaG := protected.Group("/media")
	mediaG.GET("", mediaHandler.List)
	mediaG.POST("", mediaHandler.Upload, echomw.BodyLimit("210MB"))
	mediaG.GET("/:id", mediaHandler.Get)
	mediaG.GET("/:id/similar", mediaHandler.Similar)
	mediaG.DELETE("/:id", mediaHandler.Delete)
	mediaG.PATCH("/:id", mediaHandler.Update)
	mediaG.PUT("/bulk/move", mediaHandler.BulkMove)
	mediaG.GET("/files/*", mediaHandler.ServeFile)
	mediaG.POST("/bulk/favorite", mediaHandler.BulkFavorite)
	mediaG.POST("/bulk/trash", mediaHandler.BulkTrash)
	mediaG.POST("/bulk/restore", mediaHandler.BulkRestore)
	mediaG.POST("/empty-trash", mediaHandler.EmptyTrash)
	mediaG.POST("/bulk/vault", mediaHandler.BulkVault)
	mediaG.POST("/batch/transcode-status", mediaHandler.BatchTranscodeStatus)
	mediaG.POST("/resolve-duplicate", mediaHandler.ResolveDuplicate)
	mediaG.GET("/dashboard", mediaHandler.Dashboard)
	mediaG.GET("/duplicates", mediaHandler.Duplicates)
	mediaG.GET("/search", mediaHandler.Search)
	mediaG.POST("/:id/retry-processing", mediaHandler.RetryProcessing)
	mediaG.POST("/:id/save-editor", mediaHandler.SaveEditor, echomw.BodyLimit("70MB"))
	mediaG.PATCH("/hash/:hash", mediaHandler.UpdateByHash)
	mediaG.POST("/nuke", mediaHandler.Nuke)
	mediaG.POST("/auto-cleanup", mediaHandler.AutoCleanup)
	mediaG.GET("/count/tagged", mediaHandler.CountTagged)
	mediaG.GET("/count/scored", mediaHandler.CountScored)
	mediaG.GET("/ai/status", mediaHandler.AIStatus)

	protected.GET("/people", mediaHandler.PeopleList)
	protected.GET("/people/:id", mediaHandler.PersonGet)
	protected.PATCH("/people/:id", mediaHandler.PersonRename)
	protected.DELETE("/people/:id", mediaHandler.PersonDelete)
	protected.POST("/people/merge", mediaHandler.PersonMerge)
	protected.GET("/people/:id/merge-candidates", mediaHandler.PersonMergeCandidates)
	protected.POST("/people/:id/move-media", mediaHandler.PersonMoveMedia)
	protected.POST("/people/recluster", mediaHandler.PersonRecluster)
	protected.POST("/people/:id/split", mediaHandler.PersonSplit)
	protected.POST("/people/:id/remove", mediaHandler.PersonRemove)
	protected.GET("/people/faces/:faceId/crop", mediaHandler.FaceCrop)

	foldersG := protected.Group("/folders")
	foldersG.GET("", folderHandler.List)
	foldersG.POST("", folderHandler.Create)
	foldersG.PUT("/:id", folderHandler.Update)
	foldersG.DELETE("/:id", folderHandler.Delete)

	configSvc := configH.NewService(global)
	configHandler := configH.NewHandler(configSvc, auditRec)
	configG := protected.Group("/config")
	configG.GET("", configHandler.Get)
	configG.PUT("", configHandler.Update, authSvc.RequireAdmin)
	configG.GET("/storage-default", configHandler.GetStorageDefault)
	configG.PUT("/storage-default", configHandler.UpdateStorageDefault, authSvc.RequireAdmin)

	usersSvc := userH.NewService(global, tenantPool)
	usersHandler := userH.NewHandler(usersSvc, mediaStorage, vaultMgr, auditRec)
	usersG := protected.Group("/users")
	usersG.POST("/me/profile-image", usersHandler.UploadProfileImage)
	usersG.GET("/me", usersHandler.GetProfile)
	usersG.PUT("/me", usersHandler.UpdateProfile)
	usersG.PUT("/me/storage-limit", usersHandler.UpdateStorageLimit, authSvc.RequireAdmin)
	usersG.POST("/me/setup-complete", usersHandler.SetupComplete)
	usersG.POST("/me/vault-pin", usersHandler.SetVaultPin)
	usersG.POST("/me/vault-pin/verify", usersHandler.VerifyVaultPin)
	usersG.DELETE("/me/vault-pin", usersHandler.DisableVaultPin)
	usersG.GET("/me/vault-pin/status", usersHandler.GetVaultPinStatus)
	usersG.DELETE("/me/vault-lock", usersHandler.LockVault)
	usersG.PUT("/me/username", usersHandler.UpdateUsername)
	usersG.GET("/me/storage-usage", usersHandler.GetStorageUsage)

	systemG := protected.Group("/system")
	systemG.GET("/stats", systemHandler.Stats)
	systemG.GET("/logs", systemHandler.Logs)
	systemG.POST("/logs", systemHandler.CreateLog)
	systemG.GET("/metrics", metricsHandler, authSvc.RequireAdmin)

	e.Server.RegisterOnShutdown(rl.Close)
	e.Server.RegisterOnShutdown(authRL.Close)
	e.Server.RegisterOnShutdown(registerRL.Close)

	return &Runtime{Echo: e, mediaHandler: mediaHandler, closeAI: aiSvc.Close}
}
