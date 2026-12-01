package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/AspirinMX/dot/internal/adapter/mcp"
	"github.com/AspirinMX/dot/internal/adapter/openai"
	"github.com/AspirinMX/dot/internal/adapter/postgres"
	"github.com/AspirinMX/dot/internal/adapter/push"
	"github.com/AspirinMX/dot/internal/adapter/redis"
	"github.com/AspirinMX/dot/internal/adapter/rustfs"
	"github.com/AspirinMX/dot/internal/adapter/tavily"
	"github.com/AspirinMX/dot/internal/adapter/telemetry"
	"github.com/AspirinMX/dot/internal/adapter/temporal"
	"github.com/AspirinMX/dot/internal/core/account"
	"github.com/AspirinMX/dot/internal/core/agent"
	"github.com/AspirinMX/dot/internal/core/agent/tools"
	"github.com/AspirinMX/dot/internal/core/chat"
	"github.com/AspirinMX/dot/internal/core/media"
	"github.com/AspirinMX/dot/internal/core/memory/working"
	"github.com/AspirinMX/dot/internal/delivery/httpapi"
	"github.com/AspirinMX/dot/internal/delivery/ws"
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
	Config     Config
	Logger     *slog.Logger
	Server     *http.Server
	DB         *postgres.DB
	Redis      *redis.Client
	RustFS     *rustfs.Store
	Temporal   *temporal.Client
	StopTracer func(context.Context) error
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

	// Repositories
	accountRepo := postgres.NewAccountRepository(db)
	chatRepo := postgres.NewChatRepository(db)
	agentRepo := postgres.NewAgentRepository(db)
	workingRepo := postgres.NewWorkingMemoryRepository(db)
	mediaRepo := postgres.NewMediaRepository(db)
	mcpRepo := postgres.NewMCPRepository(db)

	// Core services
	accountSvc := account.NewService(accountRepo, rdb, account.Config{
		JWTSecret:  cfg.JWTSecret,
		AccessTTL:  cfg.JWTAccessTTL,
		RefreshTTL: cfg.JWTRefreshTTL,
	})
	workingSvc := working.NewService(workingRepo, rdb)
	mediaSvc := media.NewService(mediaRepo, rfs, rdb)
	mcpSvc := agent.NewMCPService(mcpRepo, mcp.NewClient(0), cfg.EncryptionKey)
	chatSvc := chat.NewService(chatRepo, rdb, rdb, dispatcher, dispatcher, workingSvc)
	llmClient := openai.NewClient(openai.Config{
		APIKey:  cfg.OpenAIAPIKey,
		BaseURL: cfg.OpenAIBaseURL,
	})
	tavilyClient := tavily.NewClient(tavily.Config{
		APIKey:   cfg.TavilyAPIKey,
		BaseURL:  cfg.TavilyBaseURL,
		CacheTTL: cfg.TavilyCacheTTL,
	}, rdb)
	pushClient := push.NewExpoClient(push.ExpoConfig{
		Endpoint:    cfg.ExpoPushEndpoint,
		AccessToken: cfg.ExpoPushAccessToken,
		Enabled:     cfg.ExpoPushEnabled,
	})
	reviewer := agent.NewLLMReviewer(llmClient, cfg.ReviewerModel, cfg.ReviewerReasoningEffort)
	userMeta := userMetaBridge{accounts: accountSvc}

	agentTools := []agent.Tool{
		tools.NewSendMessageTool(chatSvc, userMeta, rdb, pushClient),
		tools.NewTimelineReadTool(chatSvc),
	}
	agentTools = append(agentTools, tools.NewWorkingMemoryTools(workingSvc, working.UpdatedByMainAgent)...)
	agentTools = append(agentTools, tools.NewTavilyTools(tavilyClient)...)
	agentTools = append(agentTools, tools.NewScheduleTools(chatSvc)...)

	agentEngine := agent.NewEngine(agent.EngineDeps{
		Config: agent.EngineConfig{
			CompactModel:           cfg.CompactModel,
			CompactReasoningEffort: cfg.CompactReasoningEffort,
			CuratorModel:           cfg.CuratorModel,
			CuratorReasoningEffort: cfg.CuratorReasoningEffort,
		},
		Store:    agentRepo,
		LLM:      llmClient,
		Chat:     chatSvc,
		Media:    mediaSvc,
		Working:  workingSvc,
		UserMeta: userMeta,
		Realtime: rdb,
		Push:     pushClient,
		Reviewer:     reviewer,
		Tools:        agentTools,
		DynamicTools: mcpSvc,
	})

	wsHub := ws.NewHub(accountSvc, chatSvc, rdb, logger, cfg.CORSAllowedOrigins)

	engine := httpapi.NewEngine(httpapi.ServerOptions{
		AppEnv:             cfg.AppEnv,
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		Logger:             logger,
		ReadinessChecks: []httpapi.ReadinessCheck{
			{Name: "postgres", Check: db.Ping},
			{Name: "redis", Check: rdb.Ping},
			{Name: "rustfs", Check: rfs.Ping},
			{Name: "temporal", Check: tc.Ping},
		},
	})

	httpapi.RegisterV1Routes(engine, httpapi.RoutesDeps{
		Accounts:      accountSvc,
		Chat:          chatSvc,
		Agent:         agentEngine,
		WorkingMemory: workingSvc,
		Media:         mediaSvc,
		MCP:           mcpSvc,
		Dispatcher:    dispatcher,
		WSHandler:     wsHub.HandleWS,
	})

	srv := &http.Server{
		Addr:    cfg.APIAddr,
		Handler: engine,
	}

	return &APIApp{
		Config:     cfg,
		Logger:     logger,
		Server:     srv,
		DB:         db,
		Redis:      rdb,
		RustFS:     rfs,
		Temporal:   tc,
		StopTracer: stopTracer,
	}, nil
}

// Close releases all infrastructure connections gracefully.
func (a *APIApp) Close(ctx context.Context) {
	if a.Temporal != nil {
		a.Temporal.Close()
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
