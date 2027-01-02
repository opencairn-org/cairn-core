package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	connectadapter "github.com/opencairn-org/cairn-core/internal/adapter/primary/connect"
	emailadapter "github.com/opencairn-org/cairn-core/internal/adapter/secondary/email"
	geocodeadapter "github.com/opencairn-org/cairn-core/internal/adapter/secondary/geocode"
	natsadapter "github.com/opencairn-org/cairn-core/internal/adapter/secondary/nats"
	oidcadapter "github.com/opencairn-org/cairn-core/internal/adapter/secondary/oidc"
	"github.com/opencairn-org/cairn-core/internal/adapter/secondary/postgres"
	s3adapter "github.com/opencairn-org/cairn-core/internal/adapter/secondary/s3"
	webhookadapter "github.com/opencairn-org/cairn-core/internal/adapter/secondary/webhook"
	"github.com/opencairn-org/cairn-core/internal/auth"
	"github.com/opencairn-org/cairn-core/internal/config"
	"github.com/opencairn-org/cairn-core/internal/domain"
	dmatch "github.com/opencairn-org/cairn-core/internal/domain/match"
	"github.com/opencairn-org/cairn-core/internal/port"
	"github.com/opencairn-org/cairn-core/internal/usecase/account"
	accountsuc "github.com/opencairn-org/cairn-core/internal/usecase/accounts"
	"github.com/opencairn-org/cairn-core/internal/usecase/activity"
	"github.com/opencairn-org/cairn-core/internal/usecase/activityexport"
	"github.com/opencairn-org/cairn-core/internal/usecase/admin"
	attachmentuc "github.com/opencairn-org/cairn-core/internal/usecase/attachment"
	"github.com/opencairn-org/cairn-core/internal/usecase/audit"
	authuc "github.com/opencairn-org/cairn-core/internal/usecase/auth"
	"github.com/opencairn-org/cairn-core/internal/usecase/besteffort"
	"github.com/opencairn-org/cairn-core/internal/usecase/dashboard"
	"github.com/opencairn-org/cairn-core/internal/usecase/enrollment"
	"github.com/opencairn-org/cairn-core/internal/usecase/fleet"
	gearuc "github.com/opencairn-org/cairn-core/internal/usecase/gear"
	geocodeuc "github.com/opencairn-org/cairn-core/internal/usecase/geocode"
	"github.com/opencairn-org/cairn-core/internal/usecase/instance"
	"github.com/opencairn-org/cairn-core/internal/usecase/invite"
	"github.com/opencairn-org/cairn-core/internal/usecase/jobs"
	"github.com/opencairn-org/cairn-core/internal/usecase/livefeed"
	"github.com/opencairn-org/cairn-core/internal/usecase/maintenance"
	matchuc "github.com/opencairn-org/cairn-core/internal/usecase/match"
	metricsuc "github.com/opencairn-org/cairn-core/internal/usecase/metrics"
	"github.com/opencairn-org/cairn-core/internal/usecase/moderation"
	"github.com/opencairn-org/cairn-core/internal/usecase/notification"
	"github.com/opencairn-org/cairn-core/internal/usecase/pipeline"
	"github.com/opencairn-org/cairn-core/internal/usecase/providerlink"
	"github.com/opencairn-org/cairn-core/internal/usecase/quota"
	"github.com/opencairn-org/cairn-core/internal/usecase/segment"
	"github.com/opencairn-org/cairn-core/internal/usecase/segmentrank"
	"github.com/opencairn-org/cairn-core/internal/usecase/segmentview"
	"github.com/opencairn-org/cairn-core/internal/usecase/sharing"
	syncuc "github.com/opencairn-org/cairn-core/internal/usecase/sync"
	"github.com/opencairn-org/cairn-core/internal/usecase/trainingload"
	"github.com/opencairn-org/cairn-core/internal/usecase/useradmin"
	"github.com/opencairn-org/cairn-core/internal/usecase/view"
	"github.com/opencairn-org/cairn-core/internal/usecase/webhooks"
)

// App is the constructed dependency graph the HTTP server uses.
//
// Building it lives in newApp; HTTP handlers (Connect-RPC, REST, GraphQL)
// reach into App's fields to invoke use cases. Keeping construction in
// one place makes the binary's surface obvious and testable — every
// production wire-up goes through here.
type App struct {
	// Adapters
	QuotaMaxActivities int
	// DefaultPollInterval is the instance-wide reconcile cadence
	// (SchedulerConfig.PollingInterval) — surfaced to the UI so the
	// per-connection override setting can say what "instance default" means.
	DefaultPollInterval    time.Duration
	Tx                     *postgres.TxManager
	Activities             *postgres.ActivityRepo
	UserSettings           *postgres.UserSettingsRepo
	Users                  *postgres.UserRepo
	Streams                *postgres.StreamRepo
	BestEfforts            *postgres.BestEffortRepo
	CustomBestEffortRepo   *postgres.CustomBestEffortRepo
	SourcePreviewRepo      *postgres.SourcePreviewRepo
	Segments               *postgres.SegmentRepo
	Metrics                *postgres.MetricRepo
	Notifications          port.NotificationRepo // postgres repo wrapped by notification.BroadcastRepo
	NotificationHub        *notification.Hub
	NotificationPrefs      *postgres.NotificationPreferenceRepo
	WebhookEndpoints       *postgres.WebhookEndpointRepo
	QuietHours             *postgres.QuietHoursRepo
	NotificationDeliveries *postgres.NotificationDeliveryRepo
	Follows                *postgres.FollowRepo
	FederationKeys         *postgres.FederationKeyRepo
	FederationActors       *postgres.FederationActorRepo
	FederationFollows      *postgres.FederationFollowRepo
	FederationDeliveries   *postgres.FederationDeliveryRepo
	FederationBlocks       *postgres.FederationBlockRepo
	InboxDedup             *postgres.InboxDedupRepo
	FederationFeed         *postgres.FederationFeedRepo
	Visibility             *postgres.VisibilityRepo
	ShareLinks             *postgres.ShareLinkRepo
	Engagement             *postgres.EngagementRepo
	Blocks                 *postgres.BlockRepo
	Reports                *postgres.ReportRepo
	Moderation             *postgres.ModerationRepo
	Quotas                 *postgres.QuotaRepo
	Clubs                  *postgres.ClubRepo
	ExternalAccounts       *postgres.ExternalAccountRepo
	WorkerEnrollments      *postgres.WorkerEnrollmentRepo
	WorkerPools            port.WorkerPoolRepo
	// Providers is the worker-declared provider meta; providers caches it.
	Providers port.ProviderRegistry
	providers providerCache
	// CodeExchanger overrides the pool-delegated OAuth exchange (tests).
	CodeExchanger       port.ProviderCodeExchanger
	presence            presenceCache
	SigningKeys         *postgres.SigningKeyRepo
	OAuthTokens         *postgres.OAuthTokenRepo
	DeadLetters         *postgres.DeadLetterRepo
	ImportQueue         port.ImportQueueRepo
	UserProviderConfigs *postgres.UserProviderConfigRepo
	ImportEvents        *postgres.ImportEventRepo
	AthleteProfiles     *postgres.AthleteProfileRepo
	Passkeys            *postgres.PasskeyRepo
	Sessions            *postgres.SessionRepo
	LinkedIdentities    *postgres.LinkedIdentityRepo

	// OIDCProviders are configured entirely from CAIRN_OIDC_* env vars; there
	// is no client database. Empty means OIDC sign-in is disabled.
	OIDCProviders []domain.OIDCProvider

	// Auth primitives
	PasswordHasher *auth.PasswordHasher
	SecretBox      *auth.SecretBox

	// NATS adapters. All four nil-by-default; populated only when
	// cfg.NATS.URL is set. Wire-order: Bus → SecretBox → CredentialIssuer
	// → AuthCallout subscriber. The RateLimiter sits on top of the
	// Bus's KV handle.
	NATSBus              *natsadapter.Bus
	NATSCredentialIssuer *natsadapter.CredentialIssuer
	NATSAuthCallout      *natsadapter.AuthCalloutSubscriber
	RateLimiter          port.RateLimiter

	// BlobStore is the S3-compatible blob adapter. Nil only under the
	// explicit CAIRN_STORAGE_DRIVER=none opt-out (config.Validate refuses
	// to start the s3 driver without credentials). Code paths that emit
	// presigned URLs (worker blob upload, user-facing raw-download
	// endpoint) check for nil and return Unavailable; claim-checked worker
	// results then dead-letter.
	BlobStore port.BlobStore

	// Email is the outbound email adapter (port.EmailSender). Nil when
	// EMAIL_ADAPTER=none; callers skip the email channel.
	Email port.EmailSender

	// Use cases
	RecomputeActivity       *activity.RecomputeActivityFromSources
	Pipeline                *pipeline.Pipeline // ingest → re-cluster → follow-ups; edits' follow-ups
	Callers                 *authuc.Callers    // credential → user, shared by REST and Connect
	Shares                  *sharing.Links
	IngestActivity          *activity.IngestActivityFromWorker
	ReclusterBucket         *matchuc.ReclusterBucket
	SourceActions           *activity.SourceActions
	ActivityEditor          *activity.Editor
	SourceLinks             *matchuc.SourceLinks
	Visibility2             *view.Visibility // shared visibility resolver (REST + Connect)
	Exports                 *activityexport.Exports
	Overviews               *dashboard.Overviews
	Searches                *dashboard.Searches
	Feeds                   *view.Feeds
	Details                 *view.Details
	Stats                   *dashboard.Stats
	SegmentViews            *segmentview.Segments
	HealthViews             *dashboard.Health
	MetricStore             *metricsuc.Store
	Accounts                *providerlink.Accounts
	AccountRemover          *accountsuc.Remover
	ClubViews               *view.Clubs
	ProfileViews            *view.Profiles
	QuotaViews              *quota.Policy
	NotificationPreferences *notification.Preferences
	AttachmentVariants      *attachmentuc.Variants
	// ActivityEvents is the per-user live feed behind StreamActivityEvents.
	ActivityEvents *livefeed.Hub[domain.UserID, domain.ActivityEvent]
	// AdminEvents is the operator channel behind StreamAdminEvents.
	AdminEvents *connectadapter.AdminEventHub
	// Self-service account use cases, shared by /api and AuthService.
	AccountTokens  *account.Tokens
	SessionMgmt    *account.Sessions
	Passwords      *account.Passwords
	Identities     *account.Identities
	Profiles       *account.Profiles
	AuthorizedApps *account.AuthorizedApps
	// DeviceAuthorizations approves RFC 8628 device sign-ins (browser page and RPCs).
	DeviceAuthorizations *account.DeviceAuthorizations
	// SecondFactor runs the passkey-after-password step (nil when passkeys are off).
	SecondFactor *authuc.SecondFactor
	// PasswordChange enforces must_change_password at password sign-in.
	PasswordChange  *authuc.PasswordChangeRequired
	LoginChallenges *postgres.LoginChallengeRepo
	// LoginGuard throttles password sign-in failures and raises auth-flood events.
	LoginGuard *authuc.LoginGuard
	// AuditLog records and lists the audit trail; UserAdmin is admin user management.
	AuditLog  *audit.Recorder
	AuditRepo *postgres.AuditRepo
	UserAdmin *useradmin.Users
	// Instance-level admin: settings, email check, health; invite management.
	InstanceSettingsRepo *postgres.InstanceSettingsRepo
	InstanceSettings     *instance.Settings
	TestEmail            *instance.TestEmail
	SystemHealth         *instance.Health
	InviteAdmin          *invite.Admin
	Jobs                 *jobs.Jobs
	Orphans              *jobs.Orphans
	Fleet                *fleet.Fleet
	ModReports           *moderation.Reports
	FedBlocks            *moderation.Blocks
	MergeDefaults        *instance.MergeDefaults
	Ops                  *instance.Ops
	// WebhookTokens lists and rotates the per-account webhook signing secrets.
	WebhookTokens *webhooks.Tokens
	// Maintenance runs the admin-triggered instance-wide recomputations.
	Maintenance *maintenance.Runner
	// EmailAdapter / StorageAdapter name the operator's choices (env).
	EmailAdapter, EmailFrom string
	StorageAdapter          string
	// DBPing probes the database for the health report.
	DBPing func(ctx context.Context) error
	// Content mints the signed URLs binary content is delivered under; set by
	// mountContent (needs the HTTP config).
	Content                  port.ContentSigner
	FieldOverrides           port.FieldOverrideRepo
	ClassOverrides           port.ClassificationOverrideRepo
	Attachments              port.AttachmentRepo
	SourceDenylist           port.SourceDenylistRepo
	Health                   port.HealthRepo
	Gear                     *gearuc.Service
	ComputeBestEfforts       *besteffort.ComputeBestEffortsForSource
	CustomBestEfforts        *besteffort.Customs
	SourcePreviews           *activity.SourcePreviews
	SegmentAuthoring         *segment.Authoring
	ProviderSegments         *segment.ProviderSegments
	MatchSegments            *segment.MatchSegmentsForActivity
	ComputeSegmentRanks      *segmentrank.ComputeSegmentRanks
	ComputeTrainingLoad      *trainingload.ComputeTrainingLoadForUser
	DispatchPR               *notification.DispatchPRNotifications
	DeliverNotifications     *notification.DeliverNotifications
	NotifyAccountNeedsReauth *notification.NotifyAccountNeedsReauth
	NotifyWorkerOffline      *notification.NotifyWorkerOffline
	NotifyGearDecision       *notification.NotifyGearDecision
	ComputeStartPlace        *geocodeuc.ComputeStartPlace
	CreateUser               *admin.CreateUser
	BootstrapAdmin           *admin.BootstrapAdmin
	Invites                  *postgres.InviteRepo
	CreateInvite             *invite.CreateInvite
	RedeemInvite             *invite.RedeemInvite
	PATs                     *postgres.PATRepo
	AuthTokens               *postgres.AuthTokenRepo
	OAuth                    *postgres.OAuthServerRepo

	// ReconcileAccount is nil until a JobBus adapter (NATS) is wired.
	// The reconcile scheduler goroutine in serve.go checks for nil
	// before starting; admin endpoints likewise.
	ReconcileAccount *syncuc.ReconcileExternalAccount

	// Worker-enrollment use cases. CreateWorkerEnrollment + Revoke
	// work without any NATS adapter — the admin can pre-authorise
	// workers and generate tokens even before the auth-callout
	// handler exists. ProcessAuthCallout is built but not yet
	// reachable (needs NATS adapter to subscribe to $SYS.REQ.USER.AUTH).
	CreateWorkerEnrollment *enrollment.CreateWorkerEnrollment
	RevokeWorkerEnrollment *enrollment.RevokeWorkerEnrollment

	// ProcessAuthCallout exists only when the NATS adapter is wired —
	// it depends on the CredentialIssuer for JWT minting.
	ProcessAuthCallout *enrollment.ProcessAuthCallout

	// OIDCLogin is the user-facing OIDC use case. Wired only when at
	// least one oidc_client row is enabled — otherwise the routes
	// stay unregistered.
	OIDCLogin *authuc.OIDCLogin

	// Federation publishing context (Phase 3). PublicBaseURL is the
	// externally-visible origin used to build actor + object URLs;
	// FederationEnabled mirrors the instance flag so the post-ingest
	// publish step can short-circuit when federation is off.
	PublicBaseURL string
	// SessionTTL bounds every session this instance issues.
	SessionTTL time.Duration
	// SessionIdleMax expires a session left untouched for this long.
	SessionIdleMax    time.Duration
	FederationEnabled bool
	// OAuthEnabled mirrors CAIRN_AUTH_OAUTH_ENABLED for GetInstanceInfo.
	OAuthEnabled bool
}

func newApp(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config, logger *slog.Logger) (*App, error) {
	app := &App{
		QuotaMaxActivities:  cfg.Quota.MaxActivitiesPerUser,
		DefaultPollInterval: cfg.Scheduler.PollingInterval,
		PublicBaseURL:       cfg.HTTP.PublicBaseURL,
		SessionTTL:          cfg.Auth.SessionTTL,
		SessionIdleMax:      cfg.Auth.SessionIdleMax,
		EmailAdapter:        cfg.Email.Adapter,
		EmailFrom:           cfg.Email.FromAddress,
		StorageAdapter:      "minio",
		DBPing:              pool.Ping,
		OAuthEnabled:        cfg.Auth.OAuthEnabled,
		FederationEnabled:   cfg.Federation.Enabled,
	}
	wireAppCoreRepos(app, pool, cfg)

	// OIDC providers come from CAIRN_OIDC_* env vars (no client DB). Each
	// warning names a provider entry that was skipped due to missing config.
	oidcProviders, oidcWarnings := config.LoadOIDCProviders(os.Getenv)
	for _, w := range oidcWarnings {
		logger.Warn("oidc provider config", "detail", w)
	}
	app.OIDCProviders = oidcProviders

	secretBox, err := wireAppCrypto(app, cfg)
	if err != nil {
		return nil, err
	}

	wireAppSecondaryRepos(app, pool, secretBox)
	// Notifications before ingest: the gear use cases notify on pending
	// provider records.
	if err := wireAppNotifications(app, pool, cfg, secretBox, logger); err != nil {
		return nil, err
	}
	wireAppIngestUseCases(app, pool, logger)
	wireActivityEditor(app, logger)
	wireAppAccountUseCases(app, pool)
	wireAccount(app)
	if err := wireAppNATS(ctx, app, cfg, logger); err != nil {
		return nil, err
	}

	// OIDC login use case. Constructed only when at least one provider is
	// configured; the HTTP layer gates route registration on OIDCLogin being
	// non-nil.
	if len(oidcProviders) > 0 {
		app.OIDCLogin = authuc.NewOIDCLogin(
			oidcProviders,
			app.LinkedIdentities,
			app.Sessions,
			app.Users,
			cfg.Auth.SessionTTL,
			cfg.HTTP.PublicBaseURL,
			oidcadapter.New(),
		)
	}

	if err := wireAppBlobStore(ctx, app, cfg, logger); err != nil {
		return nil, err
	}
	mirrorInstanceEnv(ctx, app, cfg, logger)
	wireOperatorAdmin(app, logger)
	// After the blob store: variants need it (nil → nothing is derived).
	app.AttachmentVariants = attachmentuc.NewVariants(app.Attachments, app.BlobStore, logger)
	wireAppGeocoder(app, cfg, logger)
	wirePipeline(app, logger)
	wireRestUseCases(app, logger)
	wireMaintenance(app, pool)
	return app, nil
}

// wireRestUseCases builds the use cases the REST adapter needs beyond the
// shared ones above.
func wireRestUseCases(app *App, logger *slog.Logger) {
	app.Orphans = &jobs.Orphans{Activities: app.Activities, LiveWorkers: liveWorkerNames(app, logger)}
	if app.WorkerPools != nil {
		app.Orphans.Pools = app.WorkerPools
	}
	app.Callers = &authuc.Callers{}
	if app.Sessions != nil {
		app.Callers.Sessions = app.Sessions
	}
	if app.PATs != nil {
		app.Callers.PATs = app.PATs
	}
	if app.OAuth != nil {
		app.Callers.OAuth = app.OAuth
	}
	if app.Users != nil {
		app.Callers.Users = app.Users
	}
	app.Callers.SessionIdleMax = app.SessionIdleMax
	app.Shares = &sharing.Links{Activities: app.Activities}
	if app.ShareLinks != nil {
		app.Shares.Repo = app.ShareLinks
	}
}

// wirePipeline assembles the write path over the stages wired above and hands
// it to the edit paths that owe follow-ups.
func wirePipeline(app *App, logger *slog.Logger) {
	p := &pipeline.Pipeline{
		Activities: app.Activities, Ingester: app.IngestActivity, Recluster: app.ReclusterBucket, Recompute: app.RecomputeActivity,
		BestEfforts: app.ComputeBestEfforts, Segments: app.MatchSegments, TrainingLoad: app.ComputeTrainingLoad, PRs: app.DispatchPR,
		Federation: newFederationPublisher(app, logger), Log: logger,
		Tx: app.Tx, Lock: app.Tx,
	}
	if app.FieldOverrides != nil {
		p.FieldOverrides = app.FieldOverrides
	}
	if app.Streams != nil {
		p.Streams = app.Streams
	}
	if app.ActivityEvents != nil {
		p.Events = app.ActivityEvents
	}
	if app.NATSBus != nil {
		p.Bus = app.NATSBus
	}
	app.Pipeline = p
	if app.SourceActions != nil {
		app.SourceActions.FollowUps = p
	}
	if app.ActivityEditor != nil {
		app.ActivityEditor.FollowUps = p
	}
	if app.AccountRemover != nil && app.RecomputeActivity != nil {
		app.AccountRemover.Recompute = func(ctx context.Context, id domain.ActivityID) error {
			_, err := p.Remerge(ctx, id)
			return err
		}
	}
}

// wireAppCoreRepos builds the pool-only postgres repositories.
func wireAppCoreRepos(app *App, pool *pgxpool.Pool, cfg *config.Config) {
	app.Tx = postgres.NewTxManager(pool)
	app.Activities = postgres.NewActivityRepo(pool)
	app.UserSettings = postgres.NewUserSettingsRepo(pool)
	app.Users = postgres.NewUserRepo(pool)
	app.Streams = postgres.NewStreamRepo(pool)
	app.BestEfforts = postgres.NewBestEffortRepo(pool)
	app.CustomBestEffortRepo = postgres.NewCustomBestEffortRepo(pool)
	app.SourcePreviewRepo = postgres.NewSourcePreviewRepo(pool)
	app.Segments = postgres.NewSegmentRepo(pool)
	app.Metrics = postgres.NewMetricRepo(pool)
	app.NotificationHub = notification.NewHub()
	app.ActivityEvents = livefeed.New(func(e domain.ActivityEvent) domain.UserID { return e.UserID })
	app.AdminEvents = connectadapter.NewAdminEventHub()
	app.Notifications = notification.NewBroadcastRepo(postgres.NewNotificationRepo(pool), app.NotificationHub)
	app.Follows = postgres.NewFollowRepo(pool)
	app.Visibility = postgres.NewVisibilityRepo(pool)
	app.ShareLinks = postgres.NewShareLinkRepo(pool)
	app.Engagement = postgres.NewEngagementRepo(pool)
	app.Blocks = postgres.NewBlockRepo(pool)
	app.Reports = postgres.NewReportRepo(pool)
	app.Moderation = postgres.NewModerationRepo(pool)
	app.Quotas = postgres.NewQuotaRepo(pool)
	app.Clubs = postgres.NewClubRepo(pool)
	app.ExternalAccounts = postgres.NewExternalAccountRepo(
		pool,
		cfg.Scheduler.PollingInterval,
		cfg.Scheduler.WebhookDriftInterval,
	)
	app.WorkerEnrollments = postgres.NewWorkerEnrollmentRepo(pool)
	app.WorkerPools = postgres.NewWorkerPoolRepo(pool)
	app.Providers = postgres.NewProviderRepo(pool)
	app.SigningKeys = postgres.NewSigningKeyRepo(pool)
	app.Sessions = postgres.NewSessionRepo(pool)
	app.LinkedIdentities = postgres.NewLinkedIdentityRepo(pool)
}

// wireAppSecondaryRepos builds the repositories created after the secretbox.
func wireAppSecondaryRepos(app *App, pool *pgxpool.Pool, secretBox *auth.SecretBox) {
	app.OAuthTokens = postgres.NewOAuthTokenRepo(pool, secretBox)
	app.FederationKeys = postgres.NewFederationKeyRepo(pool, secretBox)
	app.FederationActors = postgres.NewFederationActorRepo(pool)
	app.FederationFollows = postgres.NewFederationFollowRepo(pool)
	app.FederationDeliveries = postgres.NewFederationDeliveryRepo(pool)
	app.FederationBlocks = postgres.NewFederationBlockRepo(pool)
	app.InboxDedup = postgres.NewInboxDedupRepo(pool)
	app.FederationFeed = postgres.NewFederationFeedRepo(pool)
	app.DeadLetters = postgres.NewDeadLetterRepo(pool)
	app.ImportQueue = postgres.NewImportQueueRepo(pool)
	app.UserProviderConfigs = postgres.NewUserProviderConfigRepo(pool, secretBox)
	app.ImportEvents = postgres.NewImportEventRepo(pool)
	app.AthleteProfiles = postgres.NewAthleteProfileRepo(pool)
	app.Passkeys = postgres.NewPasskeyRepo(pool)
	app.LoginChallenges = postgres.NewLoginChallengeRepo(pool)
	app.FieldOverrides = postgres.NewFieldOverrideRepo(pool)
	app.ClassOverrides = postgres.NewClassificationOverrideRepo(pool)
	app.Attachments = postgres.NewAttachmentRepo(pool)
	app.SourceDenylist = postgres.NewSourceDenylistRepo(pool)
	app.Health = postgres.NewHealthRepo(pool)
}

// wireAppIngestUseCases builds the ingest, recluster, gear and post-ingest compute use cases.
func wireAppIngestUseCases(app *App, pool *pgxpool.Pool, logger *slog.Logger) {
	gearRepo := postgres.NewGearRepo(pool)
	app.RecomputeActivity = activity.NewRecomputeActivityFromSources(
		app.Activities,
		app.UserSettings,
		app.AthleteProfiles,
		app.FieldOverrides,
		app.ClassOverrides,
		gearRepo,
		app.Tx,
		nil, // default time.Now
	)
	app.Gear = gearuc.NewService(
		gearRepo,
		app.ExternalAccounts,
		app.Tx,
		func(ctx context.Context, id domain.ActivityID) error {
			_, err := app.RecomputeActivity.Execute(ctx, id)
			return err
		},
		app.NotifyGearDecision.Execute,
		nil, // default time.Now
		nil, // default uuid.NewV7
	)
	app.IngestActivity = activity.NewIngestActivityFromWorker(
		app.Activities,
		app.Streams,
		app.UserSettings,
		app.RecomputeActivity,
		app.Tx,
		nil, // default time.Now
		nil, // default uuid.NewV7
	).WithUserLock(app.Tx)
	app.ReclusterBucket = matchuc.NewReclusterBucket(
		app.Activities,
		app.RecomputeActivity,
		app.SourceDenylist,
		app.Tx,
		nil, // default uuid.NewV7
		dmatch.DefaultOptions(),
		logger,
	).WithEvents(app.AdminEvents).WithUserLock(app.Tx)
	wireAppViews(app, logger)
	// The owner-facing source actions, shared by REST and Connect.
	app.SourceActions = activity.NewSourceActions(app.Activities, app.SourceDenylist, app.RecomputeActivity, newFederationPublisher(app, logger), nil)
	app.SourceLinks = matchuc.NewSourceLinks(app.Activities, app.ReclusterBucket)
	app.SourceActions.Events = app.ActivityEvents
	app.SourceActions.Tx, app.SourceActions.Lock = app.Tx, app.Tx
	app.SourceLinks.Events = app.ActivityEvents
	app.SourcePreviews = &activity.SourcePreviews{
		Repo: app.SourcePreviewRepo, Actions: app.SourceActions, Recompute: app.RecomputeActivity,
		Reimporter: newSourceReimporter(app, logger), Activities: app.Activities, Events: app.ActivityEvents,
	}
	wireBestEfforts(app)
	app.ComputeSegmentRanks = segmentrank.NewComputeSegmentRanks(app.Segments, app.Tx)
	app.MatchSegments = segment.NewMatchSegmentsForActivity(
		app.Activities,
		app.Streams,
		app.Segments,
		app.Tx,
		app.ComputeSegmentRanks,
		nil,                      // default time.Now
		nil,                      // default uuid.NewV7
		domain.MatchTolerances{}, // zero → DefaultMatchTolerances
		nil,                      // default slog.Default
	)
	wireSegmentWriters(app)
	app.ComputeTrainingLoad = trainingload.NewComputeTrainingLoadForUser(
		app.Activities,
		app.Metrics,
		app.Tx,
		nil, // default time.Now
		nil, // default uuid.NewV7
	)
}

// wireSegmentWriters builds native authoring and provider segment ingest.
func wireSegmentWriters(app *App) {
	app.SegmentAuthoring = &segment.Authoring{Segments: app.Segments, Activities: app.Activities, Match: app.MatchSegments}
	app.ProviderSegments = segment.NewProviderSegments(app.Segments, app.Activities)
}

// wireActivityEditor builds the owner edit use case; wirePipeline adds its follow-ups.
func wireActivityEditor(app *App, logger *slog.Logger) {
	app.ActivityEditor = activity.NewEditor(app.Activities, app.RecomputeActivity)
	app.ActivityEditor.ClassOverrides = app.ClassOverrides
	app.ActivityEditor.Gear = app.Gear
	app.ActivityEditor.Federation = newFederationPublisher(app, logger)
	app.ActivityEditor.Events = app.ActivityEvents
}

// wireAppEmail builds the email sender (gated on EMAIL_ADAPTER); nil when disabled.
func wireAppEmail(cfg *config.Config, logger *slog.Logger) (port.EmailSender, error) {
	switch cfg.Email.Adapter {
	case "smtp":
		es, err := emailadapter.NewSMTP(cfg.Email)
		if err != nil {
			return nil, err
		}
		logger.Info("email wired", "adapter", "smtp", "host", cfg.Email.SMTPHost, "from", cfg.Email.FromAddress)
		return es, nil
	case "", "none":
		logger.Info("email disabled: EMAIL_ADAPTER=none")
	default:
		logger.Warn("email adapter not implemented; disabling", "adapter", cfg.Email.Adapter)
	}
	return nil, nil
}

// wireAppNotifications builds email + notification side-channel delivery and
// the notification use cases. Built here so DispatchPR can fan PR notifications out to email.
func wireAppNotifications(app *App, pool *pgxpool.Pool, cfg *config.Config, secretBox *auth.SecretBox, logger *slog.Logger) error {
	emailSender, err := wireAppEmail(cfg, logger)
	if err != nil {
		return err
	}
	app.Email = emailSender
	app.NotificationPrefs = postgres.NewNotificationPreferenceRepo(pool)
	app.WebhookEndpoints = postgres.NewWebhookEndpointRepo(pool, secretBox)
	app.QuietHours = postgres.NewQuietHoursRepo(pool)
	app.NotificationDeliveries = postgres.NewNotificationDeliveryRepo(pool)
	app.DeliverNotifications = notification.NewDeliverNotifications(
		app.Users, app.Notifications, app.NotificationPrefs, emailSender, app.WebhookEndpoints, webhookadapter.New(), app.QuietHours, app.NotificationDeliveries, cfg.HTTP.PublicBaseURL, logger,
	)

	app.DispatchPR = notification.NewDispatchPRNotifications(
		app.Segments,
		app.Notifications,
		app.Tx,
		app.DeliverNotifications,
		nil, // default time.Now
		nil, // default uuid.NewV7
	)
	app.DispatchPR.Events = app.ActivityEvents
	app.NotifyAccountNeedsReauth = notification.NewNotifyAccountNeedsReauth(
		app.ExternalAccounts,
		app.Notifications,
		app.Tx,
		app.DeliverNotifications,
		nil, // default time.Now
		nil, // default uuid.NewV7
	)
	app.NotifyWorkerOffline = notification.NewNotifyWorkerOffline(
		app.Users,
		app.Notifications,
		app.Tx,
		app.DeliverNotifications,
		nil, // default time.Now
		nil, // default uuid.NewV7
	)
	app.NotifyGearDecision = notification.NewNotifyGearDecision(
		app.Notifications,
		app.Tx,
		app.DeliverNotifications,
		nil, // default time.Now
		nil, // default uuid.NewV7
	)
	return nil
}

// wireAppAccountUseCases builds user/invite/token repos and use cases plus worker enrollment.
func wireAppAccountUseCases(app *App, pool *pgxpool.Pool) {
	app.CreateUser = admin.NewCreateUser(app.Users, app.PasswordHasher, nil, nil)
	app.BootstrapAdmin = admin.NewBootstrapAdmin(app.Users, app.CreateUser)
	app.Invites = postgres.NewInviteRepo(pool)
	app.AuditRepo = postgres.NewAuditRepo(pool)
	app.InstanceSettingsRepo = postgres.NewInstanceSettingsRepo(pool)
	app.CreateInvite = invite.NewCreateInvite(app.Invites, nil)
	app.RedeemInvite = invite.NewRedeemInvite(app.Invites, app.CreateUser, nil)
	app.PATs = postgres.NewPATRepo(pool)
	app.AuthTokens = postgres.NewAuthTokenRepo(pool)
	app.OAuth = postgres.NewOAuthServerRepo(pool)

	// Worker-enrollment use cases. CreateWorkerEnrollment is the
	// admin-side flow ("generate a token I can put in a worker's env").
	// RevokeWorkerEnrollment is the kill-switch. ProcessAuthCallout
	// (built but not constructed here) needs a NATSCredentialIssuer
	// adapter from the NATS layer; we'll wire it once that exists.
	app.CreateWorkerEnrollment = enrollment.NewCreateWorkerEnrollment(
		app.WorkerEnrollments,
		nil, // default time.Now
		nil, // default uuid.NewV7
		nil, // default crypto/rand
	)
	app.RevokeWorkerEnrollment = enrollment.NewRevokeWorkerEnrollment(
		app.WorkerEnrollments,
		nil, // default time.Now
	)
}

// wireAppNATS wires the NATS adapter (gated on cfg.NATS.URL).
//
// When CAIRN_NATS_URL is unset, the bus stays nil and every
// dependent capability (reconcile scheduler, auth-callout subscriber,
// rate limiter, request/reply token-fetch) silently skips. This
// keeps single-binary dev setups runnable without NATS.
//
// When set, we:
//  1. Connect (eager).
//  2. Bootstrap canonical streams + KV/OS buckets (idempotent).
//  3. Construct CredentialIssuer + AuthCalloutSubscriber.
//  4. Build the rate limiter on the cairn_rate_limits KV bucket.
//  5. Build ProcessAuthCallout (use case) on top of the issuer.
//  6. Build ReconcileExternalAccount on top of the bus.
func wireAppNATS(ctx context.Context, app *App, cfg *config.Config, logger *slog.Logger) error {
	if cfg.NATS.URL == "" {
		logger.Info("nats: CAIRN_NATS_URL unset — async layer disabled, single-process mode")
		return nil
	}
	bus, err := natsadapter.NewBus(ctx, cfg.NATS, logger)
	if err != nil {
		return err
	}

	// Stream / KV / Object-Store bootstrap. Idempotent — see
	// docs/architecture.md §2 for the configs.
	if err := bus.BootstrapStreams(ctx); err != nil {
		return err
	}
	// Workers compare their release with this (docs/adr/0005).
	if kv, err := bus.KV(natsadapter.KVCoreInfo); err == nil {
		info, _ := json.Marshal(map[string]string{"release": Version})
		if _, err := kv.Put(ctx, "info", info); err != nil {
			logger.Warn("publish core info failed", "error", err)
		}
	}

	credentialIssuer := natsadapter.NewCredentialIssuer(app.SigningKeys, app.SecretBox, cfg.NATS.WorkerAccount)

	// Build the rate limiter on the rate-limits KV bucket. The
	// server-side limiter is intentionally permissive (nil
	// capacities = no buckets configured = always allow). Workers
	// pass their own per-provider capacities at construction —
	// rate-limit policy is a worker concern, not a core concern.
	rlKV, kvErr := bus.KV(natsadapter.KVRateLimits)
	if kvErr != nil {
		return kvErr
	}

	// Worker auth-callout use case. Needs the issuer.
	processAuth := enrollment.NewProcessAuthCallout(
		app.WorkerEnrollments,
		credentialIssuer,
		app.Tx,
		nil,                 // default time.Now
		nil,                 // default uuid.NewV7
		cfg.NATS.JobAckWait, // reuse as JWT TTL — typically 5min-24h
	)

	app.NATSBus = bus
	app.NATSCredentialIssuer = credentialIssuer
	app.RateLimiter = natsadapter.NewRateLimiter(rlKV, nil)
	app.ProcessAuthCallout = processAuth
	// Start() is invoked from serve.go so the subscription's
	// lifecycle matches the HTTP server's.
	if cfg.NATS.AuthCallout {
		app.NATSAuthCallout = natsadapter.NewAuthCalloutSubscriber(
			bus, processAuth, credentialIssuer, logger,
		)
	}

	// Reconciliation scheduler use case now has a real bus. The budget
	// gate skips accounts whose provider API budget is spent (live KV
	// state the workers sync from real usage headers) — polling an
	// exhausted provider only burns budget the backfill needs.
	app.ReconcileAccount = syncuc.NewReconcileExternalAccount(
		app.ExternalAccounts,
		bus,
		presenceWorkerRouter{app: app, logger: logger},
		func(ctx context.Context, a domain.ExternalAccount, pool string) bool {
			_, exhausted := providerBudget(ctx, bus, a.Provider, accountAppID(ctx, app, a), pool)
			return exhausted
		},
		reconcileHooks(app, logger),
		nil, // default time.Now
		nil, // default uuid.NewV7
	)
	return nil
}

// wireAppBlobStore wires the S3-compatible blob store. CAIRN_STORAGE_DRIVER=none
// is the only way to come up without one: file upload and manual entry still
// ingest, but claim-checked worker results dead-letter and uploads, photos and
// map snapshots are unavailable, so the opt-out is logged at Error.
func wireAppBlobStore(ctx context.Context, app *App, cfg *config.Config, logger *slog.Logger) error {
	if cfg.Storage.Disabled() {
		logger.Error("object storage disabled (CAIRN_STORAGE_DRIVER=none): provider sync results will dead-letter; uploads, photos and map snapshots are unavailable")
		return nil
	}
	if !cfg.Storage.Configured() {
		return fmt.Errorf("storage: CAIRN_STORAGE_ACCESS_KEY_ID and CAIRN_STORAGE_SECRET_ACCESS_KEY are required with CAIRN_STORAGE_DRIVER=s3")
	}
	bs, err := s3adapter.New(cfg.Storage)
	if err != nil {
		return err
	}
	// Create the configured bucket (CAIRN_STORAGE_BUCKET) if it's missing —
	// part of core bootstrap so a fresh deployment needs no out-of-band step.
	if err := bs.EnsureBucket(ctx); err != nil {
		return fmt.Errorf("ensure storage bucket: %w", err)
	}
	if err := bs.EnsureLifecycleRule(ctx, "cairn-transfer-expiry", transferPrefix, wireClampInt32(cfg.Storage.TransferExpiryDays)); err != nil {
		return fmt.Errorf("ensure transfer lifecycle: %w", err)
	}
	app.BlobStore = bs
	logger.Info("blob store wired",
		"endpoint", cfg.Storage.Endpoint,
		"bucket", cfg.Storage.Bucket,
		"path_style", cfg.Storage.UsePathStyle)
	return nil
}

// wireClampInt32 converts n to int32, saturating at the int32 bounds.
func wireClampInt32(n int) int32 {
	switch {
	case n > math.MaxInt32:
		return math.MaxInt32
	case n < math.MinInt32:
		return math.MinInt32
	default:
		return int32(n)
	}
}

// wireAppGeocoder wires the reverse-geocoder for activity start-location
// subtitles. Gated on CAIRN_GEOCODER_ENABLED (default true). The adapter
// enforces the provider's usage policy internally; the backfiller in serve.go drives it.
func wireAppGeocoder(app *App, cfg *config.Config, logger *slog.Logger) {
	if !cfg.Geocoder.Enabled {
		logger.Info("geocoder disabled: CAIRN_GEOCODER_ENABLED=false")
		return
	}
	geocoder := geocodeadapter.New(cfg.Geocoder)
	app.ComputeStartPlace = geocodeuc.NewComputeStartPlace(app.Activities, app.Streams, geocoder, logger)
	logger.Info("geocoder wired", "url", cfg.Geocoder.URL, "min_interval", cfg.Geocoder.MinInterval)
}

// wireAppViews builds the read-side use cases REST and Connect both render from.
func wireAppViews(app *App, logger *slog.Logger) {
	app.Visibility2 = view.NewVisibility(app.Blocks, app.Follows, app.Visibility)
	app.Exports = activityexport.NewExports(app.Streams)
	app.Overviews = dashboard.NewOverviews(app.Activities, nil)
	app.Searches = dashboard.NewSearches(app.Activities, app.Gear)
	var fedFeed port.FederationFeedRepo
	if app.FederationFeed != nil {
		fedFeed = app.FederationFeed
	}
	app.Feeds = view.NewFeeds(app.Activities, app.Users, app.Visibility2, fedFeed, app.FederationEnabled)
	var metrics port.MetricRepo
	if app.Metrics != nil {
		metrics = app.Metrics
	}
	var bestEfforts port.BestEffortRepo
	if app.BestEfforts != nil {
		bestEfforts = app.BestEfforts
	}
	app.Stats = dashboard.NewStats(app.Activities, metrics, bestEfforts, app.Streams, nil)
	app.SegmentViews = segmentview.NewSegments(nilIfNilSegments(app), app.Visibility2)
	app.HealthViews = dashboard.NewHealth(app.Health, nil)
	if app.Metrics != nil {
		app.MetricStore = &metricsuc.Store{Repo: app.Metrics, Health: app.Health}
		if app.ExternalAccounts != nil {
			app.MetricStore.Accounts = app.ExternalAccounts
		}
		if app.AthleteProfiles != nil {
			app.MetricStore.Athlete = app.AthleteProfiles
		}
	}
	var queue port.ImportQueueRepo
	if app.ImportQueue != nil {
		queue = app.ImportQueue
	}
	var events port.ImportEventRepo
	if app.ImportEvents != nil {
		events = app.ImportEvents
	}
	var conns port.UserProviderConfigRepo
	if app.UserProviderConfigs != nil {
		conns = app.UserProviderConfigs
	}
	var clubs port.ClubRepo
	if app.Clubs != nil {
		clubs = app.Clubs
	}
	app.ClubViews = view.NewClubs(clubs, app.Users, app.Feeds)
	app.ProfileViews = view.NewProfiles(app.Users, app.Activities, app.Follows, app.Blocks, app.Visibility2)
	wireUserViews(app)
	app.Accounts = providerlink.NewAccounts(app.ExternalAccounts, app.Activities, queue, events, conns, syncInsight{app: app, logger: logger}, nil)
	app.Details = view.NewDetails(app.Activities, app.Streams, nilIfNilSegments(app), app.AthleteProfiles, nilIfNilEngagement(app),
		app.Users, app.FieldOverrides, workerPresence{app: app, logger: logger}, app.Visibility2)
}

// nilIfNilSegments / nilIfNilEngagement keep a nil pointer from becoming a
// non-nil interface.
func nilIfNilSegments(app *App) port.SegmentRepo {
	if app.Segments == nil {
		return nil
	}
	return app.Segments
}

func nilIfNilEngagement(app *App) port.EngagementRepo {
	if app.Engagement == nil {
		return nil
	}
	return app.Engagement
}

// wireAccount builds the self-service account use cases (after the account
// repos exist); the reset link points at the SPA's /reset-password page.
func wireAccount(app *App) {
	if app.PATs != nil {
		app.AccountTokens = &account.Tokens{PATs: app.PATs}
	}
	if app.Sessions != nil {
		app.SessionMgmt = &account.Sessions{Repo: app.Sessions}
	}
	if app.Users != nil && app.AuthTokens != nil && app.Sessions != nil && app.PasswordHasher != nil {
		base := strings.TrimRight(app.PublicBaseURL, "/")
		app.Passwords = &account.Passwords{
			Users: app.Users, Hasher: app.PasswordHasher, Tokens: app.AuthTokens, Sessions: app.Sessions,
			PATs:      app.PATs,
			Mail:      app.Email,
			ResetLink: func(code string) string { return base + "/reset-password?code=" + code },
		}
	}
	if app.LinkedIdentities != nil && app.Users != nil {
		var passkeys port.PasskeyRepo
		if app.Passkeys != nil {
			passkeys = app.Passkeys
		}
		app.Identities = &account.Identities{Repo: app.LinkedIdentities, Users: app.Users, Passkeys: passkeys, Providers: app.OIDCProviders}
	}
	if app.Users != nil {
		app.Profiles = &account.Profiles{Users: app.Users}
	}
	if app.OAuth != nil {
		app.AuthorizedApps = &account.AuthorizedApps{OAuth: app.OAuth}
		app.DeviceAuthorizations = &account.DeviceAuthorizations{OAuth: app.OAuth}
	}
	if app.Passkeys != nil && app.LoginChallenges != nil && app.Users != nil {
		app.SecondFactor = &authuc.SecondFactor{Challenges: app.LoginChallenges, Users: app.Users, Passkeys: app.Passkeys}
	}
	if app.LoginChallenges != nil && app.Users != nil && app.PasswordHasher != nil {
		app.PasswordChange = &authuc.PasswordChangeRequired{Challenges: app.LoginChallenges, Users: app.Users, Hasher: app.PasswordHasher}
	}
	wireAdmin(app)
}

// wireAdmin builds the audit recorder and the admin user management.
func wireAdmin(app *App) {
	if app.AuditRepo != nil {
		app.AuditLog = &audit.Recorder{Repo: app.AuditRepo, Log: slog.Default()}
	}
	app.LoginGuard = &authuc.LoginGuard{Audit: app.AuditLog, Events: app.AdminEvents}
	if app.Users == nil {
		return
	}
	ua := &useradmin.Users{Users: app.Users, Activities: app.Activities, Create: app.CreateUser, Invites: app.CreateInvite, Audit: app.AuditLog, Events: app.AdminEvents}
	if app.Sessions != nil {
		ua.Sessions = app.Sessions
	}
	if app.PATs != nil {
		ua.PATs = app.PATs
	}
	if app.Passkeys != nil {
		ua.Passkeys = app.Passkeys
	}
	if app.LinkedIdentities != nil {
		ua.Identities = app.LinkedIdentities
	}
	if app.ExternalAccounts != nil {
		ua.ExternalAccounts = app.ExternalAccounts
	}
	if app.PasswordHasher != nil {
		ua.Hasher = app.PasswordHasher
	}
	if app.Quotas != nil {
		ua.Quotas = app.Quotas
	}
	app.UserAdmin = ua
	wireInstanceAdmin(app)
	wireModerationAdmin(app)
}

// wireModerationAdmin builds the moderation, block and merge-default use cases.
func wireModerationAdmin(app *App) {
	rep := &moderation.Reports{Users: app.Users, Audit: app.AuditLog}
	if app.Reports != nil {
		rep.Reports = app.Reports
	}
	if app.Moderation != nil {
		rep.Moderation = app.Moderation
	}
	app.ModReports = rep
	blocks := &moderation.Blocks{Audit: app.AuditLog}
	if app.FederationBlocks != nil {
		blocks.Repo = app.FederationBlocks
	}
	app.FedBlocks = blocks
	md := &instance.MergeDefaults{Audit: app.AuditLog}
	if app.UserSettings != nil {
		md.Settings = app.UserSettings
	}
	app.MergeDefaults = md
}

// wireInstanceAdmin builds the instance settings, email check, health
// report and invite management.
func wireInstanceAdmin(app *App) {
	if app.InstanceSettingsRepo != nil {
		app.InstanceSettings = &instance.Settings{Repo: app.InstanceSettingsRepo, Audit: app.AuditLog}
	}
	if app.Email != nil {
		app.TestEmail = &instance.TestEmail{Mail: app.Email}
	}
	h := &instance.Health{PingDB: app.DBPing, Mail: app.Email}
	if app.BlobStore != nil {
		h.Blobs = app.BlobStore
	}
	if app.ImportQueue != nil {
		h.Queue = app.ImportQueue
	}
	if app.DeadLetters != nil {
		h.DeadLetters = app.DeadLetters
	}
	app.SystemHealth = h
	j := &jobs.Jobs{Audit: app.AuditLog}
	if app.ImportQueue != nil {
		j.Queue = app.ImportQueue
	}
	if app.DeadLetters != nil {
		j.DeadLetters = app.DeadLetters
	}
	app.Jobs = j
	if app.CreateInvite != nil && app.Invites != nil {
		base := strings.TrimRight(app.PublicBaseURL, "/")
		app.InviteAdmin = &invite.Admin{
			Invites: app.Invites, Create: app.CreateInvite, Mail: app.Email, Audit: app.AuditLog,
			SignupURL: func(code string) string { return base + "/signup?code=" + code },
		}
	}
}

// wireBestEfforts builds the best-effort compute and the custom-window use case.
func wireBestEfforts(app *App) {
	app.ComputeBestEfforts = besteffort.NewComputeBestEffortsForSource(
		app.Activities,
		app.Streams,
		app.BestEfforts,
		app.Tx,
		nil, // default time.Now
		nil, // default uuid.NewV7
	)
	app.ComputeBestEfforts.Customs = app.CustomBestEffortRepo
	app.CustomBestEfforts = &besteffort.Customs{Repo: app.CustomBestEffortRepo, BestEfforts: app.BestEfforts, Activities: app.Activities, Compute: app.ComputeBestEfforts}
}

// mirrorInstanceEnv records the operator's email and storage choices in the
// settings row (admin UI) and points the health probe at the blob store.
func mirrorInstanceEnv(ctx context.Context, app *App, cfg *config.Config, logger *slog.Logger) {
	if app.InstanceSettingsRepo != nil {
		if err := app.InstanceSettingsRepo.MirrorEnv(ctx, cfg.Email.Adapter, app.Email != nil, cfg.Email.FromAddress, "minio", app.BlobStore != nil); err != nil {
			logger.Warn("mirror env into instance settings", "error", err)
		}
	}
	if app.SystemHealth != nil && app.BlobStore != nil {
		app.SystemHealth.Blobs = app.BlobStore
	}
}

// wireAppCrypto builds the password hasher and the secret box.
func wireAppCrypto(app *App, cfg *config.Config) (*auth.SecretBox, error) {
	app.PasswordHasher = auth.NewPasswordHasher(auth.PasswordParams{
		Time:    cfg.Auth.Argon2Time,
		Memory:  cfg.Auth.Argon2Memory,
		Threads: cfg.Auth.Argon2Threads,
		KeyLen:  cfg.Auth.Argon2KeyLen,
	})
	secretBox, err := auth.NewSecretBoxFromMasterKey(cfg.Auth.MasterEncryptionKey)
	if err != nil {
		return nil, err
	}
	app.SecretBox = secretBox
	return secretBox, nil
}

// wireOperatorAdmin builds the fleet and operations use cases, which need
// package-main helpers (presence KV, NATS keys, the background geocoder).
func wireOperatorAdmin(app *App, logger *slog.Logger) {
	app.Fleet = &fleet.Fleet{Audit: app.AuditLog, Create: app.CreateWorkerEnrollment, Revoke: app.RevokeWorkerEnrollment, Events: app.AdminEvents,
		Live: func(ctx context.Context) []domain.WorkerHeartbeat { return scanWorkerHeartbeats(ctx, app, logger) }}
	if app.WorkerPools != nil {
		app.Fleet.Pools = app.WorkerPools
	}
	if app.WorkerEnrollments != nil {
		app.Fleet.Enrollments = app.WorkerEnrollments
	}
	if app.Providers != nil {
		app.Fleet.Registry = adminProviderRegistry{app: app, logger: logger}
	}
	app.Ops = &instance.Ops{GeocodeBackfill: geocodeBackfillRunner(app, logger), Keys: natsKeyManager{app: app}, Audit: app.AuditLog}
	app.WebhookTokens = &webhooks.Tokens{Audit: app.AuditLog}
	if app.ExternalAccounts != nil {
		app.WebhookTokens.Repo = app.ExternalAccounts
	}
	// Account removal is a user action but needs the audit recorder built above.
	// Recompute is set by wirePipeline (re-merge + follow-ups).
	app.AccountRemover = &accountsuc.Remover{Accounts: app.ExternalAccounts, Activities: app.Activities, Audit: app.AuditLog}
	if app.Gear != nil {
		app.Ops.Gear = app.Gear
	}
}

// wireMaintenance builds the maintenance runner over the use-cases wired
// above; it runs last so every optional stage is already in place. The
// blob collector covers every key family an activity source or attachment
// can reference (all rows store the full object key) plus the claim-check
// transfer area; the map-image cache is left to its own lifecycle.
func wireMaintenance(app *App, pool *pgxpool.Pool) {
	r := &maintenance.Runner{Repo: postgres.NewMaintenanceRepo(pool), Jobs: postgres.NewMaintenanceJobRepo(pool), Audit: app.AuditLog, Log: slog.Default(),
		BlobPrefixes: []string{"raw/", "attachments/", "uploads/", "users/", "shared/", "transfer/"}}
	if app.BlobStore != nil {
		r.Blobs = app.BlobStore
		if lister, ok := app.BlobStore.(port.BlobLister); ok {
			r.BlobList = lister
		}
	}
	if app.MatchSegments != nil {
		r.MatchSegments = func(ctx context.Context, id domain.SourceID) error {
			_, err := app.MatchSegments.Execute(ctx, segment.Input{ActivitySourceID: id})
			return err
		}
	}
	if app.ComputeBestEfforts != nil {
		r.ComputeBestEfforts = func(ctx context.Context, id domain.SourceID) error {
			_, err := app.ComputeBestEfforts.Execute(ctx, besteffort.Input{ActivitySourceID: id})
			return err
		}
	}
	if app.RecomputeActivity != nil {
		r.RecomputeActivity = func(ctx context.Context, id domain.ActivityID) error { return reclusterAndRecompute(ctx, app, id) }
	}
	if app.ComputeTrainingLoad != nil {
		r.TrainingLoad = func(ctx context.Context, id domain.UserID) error {
			end := time.Now().UTC()
			_, err := app.ComputeTrainingLoad.Execute(ctx, trainingload.Input{UserID: id, Start: end.AddDate(0, 0, -730), End: end, WarmUpDays: 42})
			return err
		}
	}
	app.Maintenance = r
}

// reclusterAndRecompute re-derives the grouping around one activity, then
// re-merges it: the repair for a re-cluster that failed after its ingest. An
// activity an earlier step dissolved is skipped.
func reclusterAndRecompute(ctx context.Context, app *App, id domain.ActivityID) error {
	act, err := app.Activities.GetActivity(ctx, id)
	if err != nil || act.IsDeleted() {
		return nil //nolint:nilerr // dissolved by an earlier re-cluster in this run
	}
	if app.ReclusterBucket != nil {
		if _, err := app.ReclusterBucket.Execute(ctx, matchuc.Input{UserID: act.UserID, Around: act.StartTime}); err != nil {
			return fmt.Errorf("recluster: %w", err)
		}
		if act, err = app.Activities.GetActivity(ctx, id); err != nil || act.IsDeleted() {
			return nil //nolint:nilerr // merged away
		}
	}
	_, err = app.RecomputeActivity.Execute(ctx, id)
	return err
}

// wireUserViews builds the small self-service reads shared by REST and Connect.
func wireUserViews(app *App) {
	var quotas port.QuotaRepo
	if app.Quotas != nil {
		quotas = app.Quotas
	}
	app.QuotaViews = quota.NewPolicy(app.Activities, quotas, app.QuotaMaxActivities)
	app.NotificationPreferences = &notification.Preferences{}
	if app.NotificationPrefs != nil {
		app.NotificationPreferences.Repo = app.NotificationPrefs
	}
}
