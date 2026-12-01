package app

import (
	"context"
	"fmt"
	"log/slog"

	sdkworker "go.temporal.io/sdk/worker"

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
	delivtemporal "github.com/AspirinMX/dot/internal/delivery/temporal"
)

// WorkerApp holds wired dependencies for cmd/worker.
type WorkerApp struct {
	Config     Config
	Logger     *slog.Logger
	DB         *postgres.DB
	Redis      *redis.Client
	RustFS     *rustfs.Store
	Temporal   *temporal.Client
	Worker     sdkworker.Worker
	StopTracer func(context.Context) error
}

// BuildWorker constructs and wires the Temporal worker hosting AssistantLoopWorkflow & Activities.
func BuildWorker(ctx context.Context, cfg Config) (*WorkerApp, error) {
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.AppEnv)
	stopTracer, err := telemetry.InitTracer(ctx, cfg.OTELServiceName+"-worker", cfg.OTELEnabled)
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

	tc, err := temporal.Dial(cfg.TemporalAddress, cfg.TemporalNamespace, cfg.TemporalTaskQueue, logger)
	if err != nil {
		_ = rdb.Close()
		db.Close()
		_ = stopTracer(ctx)
		return nil, err
	}
	dispatcher := temporal.NewDispatcher(tc, cfg.AgentIdleTimeout)

	accountRepo := postgres.NewAccountRepository(db)
	chatRepo := postgres.NewChatRepository(db)
	agentRepo := postgres.NewAgentRepository(db)
	workingRepo := postgres.NewWorkingMemoryRepository(db)
	mediaRepo := postgres.NewMediaRepository(db)
	mcpRepo := postgres.NewMCPRepository(db)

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
	curator := agent.NewMemoryCurator(
		llmClient,
		chatSvc,
		workingSvc,
		tools.NewWorkingMemoryTools(workingSvc, working.UpdatedByMemoryCurator),
		cfg.CuratorModel,
		cfg.CuratorReasoningEffort,
	)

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

	w := sdkworker.New(tc.SDK, cfg.TemporalTaskQueue, sdkworker.Options{})
	delivtemporal.Register(w, &delivtemporal.Activities{
		Engine:   agentEngine,
		Curator:  curator,
		Signaler: dispatcher,
	})

	return &WorkerApp{
		Config:     cfg,
		Logger:     logger,
		DB:         db,
		Redis:      rdb,
		RustFS:     rfs,
		Temporal:   tc,
		Worker:     w,
		StopTracer: stopTracer,
	}, nil
}

// Close releases all infrastructure connections gracefully.
func (w *WorkerApp) Close(ctx context.Context) {
	if w.Temporal != nil {
		w.Temporal.Close()
	}
	if w.Redis != nil {
		_ = w.Redis.Close()
	}
	if w.DB != nil {
		w.DB.Close()
	}
	if w.StopTracer != nil {
		_ = w.StopTracer(ctx)
	}
}
