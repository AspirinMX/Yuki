package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/adapter/creditllm"
	"github.com/AspirinMX/yuki/internal/adapter/elasticsearch"
	"github.com/AspirinMX/yuki/internal/adapter/jsworker"
	"github.com/AspirinMX/yuki/internal/adapter/mailer"
	"github.com/AspirinMX/yuki/internal/adapter/mcp"
	"github.com/AspirinMX/yuki/internal/adapter/newsnow"
	"github.com/AspirinMX/yuki/internal/adapter/oauth"
	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/adapter/push"
	"github.com/AspirinMX/yuki/internal/adapter/redis"
	"github.com/AspirinMX/yuki/internal/adapter/rustfs"
	"github.com/AspirinMX/yuki/internal/adapter/telemetry"
	"github.com/AspirinMX/yuki/internal/adapter/temporal"
	"github.com/AspirinMX/yuki/internal/adapter/visionimage"
	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/agent/tools"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/codeexec"
	"github.com/AspirinMX/yuki/internal/core/credit"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/memory/core"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/summary"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/internal/delivery/desktopgateway"
	"github.com/AspirinMX/yuki/internal/delivery/httpapi"
	"github.com/AspirinMX/yuki/internal/delivery/ws"

	"github.com/gin-gonic/gin"
)

// userMetaBridge adapts core/account.Service to core/agent.UserMetaReader without cross-core coupling.
type userMetaBridge struct {
	accounts *account.Service
}

func (b userMetaBridge) GetUserTimezone(ctx context.Context, userID uuid.UUID) string {
	u, err := b.accounts.GetMe(ctx, userID)
	if err != nil || u.Settings.Timezone == "" {
		return "Asia/Shanghai"
	}
	return u.Settings.Timezone
}

func (b userMetaBridge) ListActivePushTokens(ctx context.Context, userID uuid.UUID) ([]string, error) {
	return b.accounts.ListActivePushTokens(ctx, userID)
}

// APIApp holds wired dependencies for cmd/api.
type APIApp struct {
	Config            Config
	Logger            *slog.Logger
	Server            *http.Server
	DB                *postgres.DB
	Redis             *redis.Client
	RustFS            *rustfs.Store
	Temporal          *temporal.Client
	JSWorker          *jsworker.Client
	StopPolicyWatcher func()
	StopTracer        func(context.Context) error
}

// BuildAPI constructs and wires the HTTP + Client WebSocket API process.
func BuildAPI(ctx context.Context, cfg Config) (*APIApp, error) {
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.AppEnv)
	stopTracer, err := telemetry.InitTracer(ctx, cfg.OTELServiceName+"-api", cfg.OTELEnabled)
	if err != nil {
		return nil, fmt.Errorf("init tracer: %w", err)
	}

	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		_ = stopTracer(ctx)
		return nil, err
	}

	rdb, err := redis.Open(ctx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil {
		db.Close()
		_ = stopTracer(ctx)
		return nil, err
	}

	rfs, err := rustfs.New(ctx, rustfs.Config{
		Endpoint:       cfg.RustFSEndpoint,
		PublicEndpoint: cfg.RustFSPublicEndpoint,
		AccessKey:      cfg.RustFSAccessKey,
		SecretKey:      cfg.RustFSSecretKey,
		Region:         cfg.RustFSRegion,
		Bucket:         cfg.RustFSBucket,
	})
	if err != nil {
		_ = rdb.Close()
		db.Close()
		_ = stopTracer(ctx)
		return nil, err
	}
	if err := rfs.EnsureBucket(ctx); err != nil {
		logger.Warn("rustfs ensure bucket failed at startup", "bucket", cfg.RustFSBucket, "error", err)
	}

	tc, err := temporal.Dial(cfg.TemporalAddress, cfg.TemporalNamespace, cfg.TemporalTaskQueue, logger)
	if err != nil {
		_ = rdb.Close()
		db.Close()
		_ = stopTracer(ctx)
		return nil, err
	}
	dispatcher := temporal.NewDispatcher(tc, cfg.AgentIdleTimeout)

	esClient, err := elasticsearch.NewClient(elasticsearch.Config{
		Addresses:     cfg.ElasticsearchURLs,
		Username:      cfg.ElasticsearchUsername,
		Password:      cfg.ElasticsearchPassword,
		EpisodicIndex: cfg.ESEpisodicIndex,
		SummaryIndex:  cfg.ESSummaryIndex,
		ContextIndex:  cfg.ESContextIndex,
		EmbeddingDims: cfg.OpenAIEmbeddingDims,
	})
	if err != nil {
		logger.Warn("elasticsearch client init failed; falling back to PG memory search", "error", err)
	}

	// Repositories
	accountRepo := postgres.NewAccountRepository(db)
	chatRepo := postgres.NewChatRepository(db)
	agentRepo := postgres.NewAgentRepository(db)
	coreRepo := postgres.NewCoreMemoryRepository(db)
	episodicRepo := postgres.NewEpisodicRepository(db)
	summaryRepo := postgres.NewSummaryRepository(db)
	mediaRepo := postgres.NewMediaRepository(db)
	mcpRepo := postgres.NewMCPRepository(db)
	auditRepo := postgres.NewAuditRepository(db)
	riskRepo := postgres.NewRiskRepository(db)
	creditRepo := postgres.NewCreditRepository(db)

	// Core services
	auditSvc := audit.NewService(auditRepo, rfs, cfg.KafkaAuditTopic)
	riskSvc := risk.NewService(riskRepo, cfg.KafkaAuditTopic, cfg.KafkaRiskPolicyTopic)
	if pol, err := riskSvc.LoadInitial(ctx); err != nil {
		logger.Warn("load initial risk policy from postgres failed; using default baseline", "error", err)
	} else {
		logger.Info("loaded active risk control policy", "version", pol.Version)
	}
	stopPolicyWatcher := startRiskPolicyWatcher(cfg, riskSvc, logger)

	mailSender := mailer.NewSMTPMailer(mailer.Config{
		Host:     cfg.SMTPHost,
		Port:     cfg.SMTPPort,
		Username: cfg.SMTPUsername,
		Password: cfg.SMTPPassword,
		From:     cfg.SMTPFrom,
	}, logger)
	oauthClient := oauth.NewClient(oauth.Config{
		CallbackBaseURL: cfg.OAuthCallbackBaseURL,
		GitHub: oauth.ProviderConfig{
			ClientID:     cfg.OAuthGitHubClientID,
			ClientSecret: cfg.OAuthGitHubSecret,
		},
		LinuxDo: oauth.ProviderConfig{
			ClientID:     cfg.OAuthLinuxDoClientID,
			ClientSecret: cfg.OAuthLinuxDoSecret,
		},
	})
	accountSvc := account.NewService(accountRepo, rdb, account.Config{
		JWTSecret:     cfg.JWTSecret,
		EncryptionKey: cfg.EncryptionKey,
		AccessTTL:     cfg.JWTAccessTTL,
		RefreshTTL:    cfg.JWTRefreshTTL,
		Mailer:        mailSender,
		OAuth:         oauthClient,
	})
	providerSvc := BuildProviderService(db, cfg)
	creditSvc := credit.NewService(creditRepo)
	mediaSvc := media.NewService(mediaRepo, rfs, rdb).WithImageProcessor(visionimage.NewProcessor())

	desktopSvc := buildDesktopService(cfg, db, creditSvc, mediaSvc, logger)
	var desktopGateway gin.HandlerFunc
	if desktopSvc != nil {
		desktopGateway = desktopgateway.New(desktopSvc, logger).Handle
	}

	runtimeSettings := newRuntimeSettingsCache(accountSvc, providerSvc, cfg)

	coreSvc := core.NewService(coreRepo, rdb)
	mcpSvc := agent.NewMCPService(mcpRepo, mcp.NewClient(0), cfg.EncryptionKey)
	summaryStarter := temporal.NewSummaryStarter(tc, cfg.TemporalSummaryTaskQueue)
	chatSvc := chat.NewService(chatRepo, rdb, rdb, dispatcher, coreSvc).
		WithDefaultModelResolver(runtimeSettings.DefaultModel).WithMediaReader(mediaSvc).
		WithSummaryStarter(summaryStarter)

	llmClient := creditllm.New(buildDynamicLLMClient(providerSvc, buildLLMAuditHook(auditSvc, riskSvc, logger)), creditSvc)
	embedClient := BuildDynamicEmbeddingClient(providerSvc, accountRepo, cfg, rdb)

	var epIndex episodic.SearchIndex
	var smIndex summary.SearchIndex
	if esClient != nil {
		epIndex = esClient
		smIndex = esClient
	}
	episodicSvc := episodic.NewService(episodicRepo, epIndex, embedClient)
	summarySvc := summary.NewService(summaryRepo, smIndex, embedClient)

	var jsWorker *jsworker.Client
	var codeExecSvc *codeexec.Service
	if cfg.JSWorkerGRPCAddr != "" {
		jsWorker, err = jsworker.NewClient(jsworker.Config{
			Address: cfg.JSWorkerGRPCAddr,
			Token:   cfg.JSWorkerToken,
		})
		if err != nil {
			return nil, fmt.Errorf("init JS worker client: %w", err)
		}
		codeExecSvc = codeexec.NewService(jsWorker).WithAudit(auditSvc).WithDefaultTimeout(cfg.JSWorkerTimeout).WithMaxCodeBytes(cfg.JSWorkerMaxCodeBytes)
	}

	tavilyClient := buildDynamicTavilyClient(providerSvc, rdb)
	newsClient := newsnow.NewClient(newsnow.Config{
		BaseURL:  cfg.NewsNowBaseURL,
		CacheTTL: cfg.NewsNowCacheTTL,
	}, rdb)
	pushClient := push.NewExpoClient(push.ExpoConfig{
		Endpoint:    cfg.ExpoPushEndpoint,
		AccessToken: cfg.ExpoPushAccessToken,
		Enabled:     cfg.ExpoPushEnabled,
	})
	reviewer := agent.NewLLMReviewer(llmClient, cfg.ReviewerModel, cfg.ReviewerReasoningEffort).
		WithModelResolver(runtimeSettings.ReviewerModel)
	userMeta := userMetaBridge{accounts: accountSvc}

	agentTools := []agent.Tool{
		tools.NewSendMessageTool(chatSvc, userMeta, rdb, pushClient, mediaSvc),
		tools.NewTimelineReadTool(chatSvc),
		tools.NewHotNewsTool(newsClient),
	}
	agentTools = append(agentTools, tools.NewCoreMemoryTools(coreSvc, core.UpdatedByMainAgent)...)
	agentTools = append(agentTools, tools.NewMemoryAndMediaTools(episodicSvc, summarySvc, mediaSvc)...)
	if desktopSvc != nil {
		agentTools = append(agentTools, tools.NewSandboxTools(desktopSvc)...)
		agentTools = append(agentTools, tools.NewBrowserTool(desktopSvc))
	}
	if codeExecSvc != nil {
		agentTools = append(agentTools, tools.NewRunCodeTool(codeExecSvc))
	}
	agentTools = append(agentTools, tools.NewTavilyTools(tavilyClient, creditSvc)...)
	agentTools = append(agentTools, tools.NewScheduleTools(chatSvc)...)

	agentEngine := agent.NewEngine(agent.EngineDeps{
		Config: agent.EngineConfig{
			CompactModel:           cfg.CompactModel,
			CompactReasoningEffort: cfg.CompactReasoningEffort,
			CuratorModel:           cfg.CuratorModel,
			CuratorReasoningEffort: cfg.CuratorReasoningEffort,
			CompactModelResolver:   runtimeSettings.CompactModel,
			PTCMode:                cfg.AgentPTCMode,
		},
		Store:          agentRepo,
		ProgramJournal: agentRepo,
		LLM:            llmClient,
		Chat:           chatSvc,
		Media:          mediaSvc,
		Core:           coreSvc,
		Summary:        summaryStarter,
		UserMeta:       userMeta,
		Realtime:       rdb,
		Push:           pushClient,
		Reviewer:       reviewer,
		ToolAVC:        riskSvc,
		Audit:          auditSvc,
		Tools:          agentTools,
		DynamicTools:   mcpSvc,
	})

	wsHub := ws.NewHub(accountSvc, chatSvc, rdb, logger, cfg.CORSAllowedOrigins)

	readiness := []httpapi.ReadinessCheck{
		{Name: "postgres", Check: db.Ping},
		{Name: "redis", Check: rdb.Ping},
		{Name: "rustfs", Check: rfs.Ping},
		{Name: "temporal", Check: tc.Ping},
	}
	if esClient != nil {
		readiness = append(readiness, httpapi.ReadinessCheck{Name: "elasticsearch", Check: esClient.Ping})
	}

	engine := httpapi.NewEngine(httpapi.ServerOptions{
		AppEnv:             cfg.AppEnv,
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		Logger:             logger,
		ReadinessChecks:    readiness,
	})

	httpapi.RegisterV1Routes(engine, httpapi.RoutesDeps{
		Accounts:       accountSvc,
		Chat:           chatSvc,
		Credit:         creditSvc,
		Agent:          agentEngine,
		CoreMemory:     coreSvc,
		Episodic:       episodicSvc,
		Desktop:        desktopSvc,
		Audit:          auditSvc,
		Risk:           riskSvc,
		Providers:      providerSvc,
		Media:          mediaSvc,
		MCP:            mcpSvc,
		Dispatcher:     dispatcher,
		RateLimiter:    rdb,
		WSHandler:      wsHub.HandleWS,
		DesktopGateway: desktopGateway,
	})

	srv := &http.Server{
		Addr:    cfg.APIAddr,
		Handler: engine,
	}

	return &APIApp{
		Config:            cfg,
		Logger:            logger,
		Server:            srv,
		DB:                db,
		Redis:             rdb,
		RustFS:            rfs,
		Temporal:          tc,
		JSWorker:          jsWorker,
		StopPolicyWatcher: stopPolicyWatcher,
		StopTracer:        stopTracer,
	}, nil
}

// Close releases all infrastructure connections gracefully.
func (a *APIApp) Close(ctx context.Context) {
	if a.StopPolicyWatcher != nil {
		a.StopPolicyWatcher()
	}
	if a.Temporal != nil {
		a.Temporal.Close()
	}
	if a.JSWorker != nil {
		_ = a.JSWorker.Close()
	}
	if a.Redis != nil {
		_ = a.Redis.Close()
	}
	if a.DB != nil {
		a.DB.Close()
	}
	if a.StopTracer != nil {
		_ = a.StopTracer(ctx)
	}
}
