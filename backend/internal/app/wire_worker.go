package app

import (
	"context"
	"fmt"
	"log/slog"

	sdkworker "go.temporal.io/sdk/worker"

	"github.com/AspirinMX/yuki/internal/adapter/cubesandbox"
	"github.com/AspirinMX/yuki/internal/adapter/elasticsearch"
	"github.com/AspirinMX/yuki/internal/adapter/jsworker"
	"github.com/AspirinMX/yuki/internal/adapter/mcp"
	"github.com/AspirinMX/yuki/internal/adapter/newsnow"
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
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/working"
	"github.com/AspirinMX/yuki/internal/core/proactive"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
	delivtemporal "github.com/AspirinMX/yuki/internal/delivery/temporal"
)

// WorkerApp holds wired dependencies for cmd/worker.
type WorkerApp struct {
	Config            Config
	Logger            *slog.Logger
	DB                *postgres.DB
	Redis             *redis.Client
	RustFS            *rustfs.Store
	Temporal          *temporal.Client
	Worker            sdkworker.Worker
	JSWorker          *jsworker.Client
	StopPolicyWatcher func()
	StopTracer        func(context.Context) error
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

	esClient, err := elasticsearch.NewClient(elasticsearch.Config{
		Addresses:     cfg.ElasticsearchURLs,
		Username:      cfg.ElasticsearchUsername,
		Password:      cfg.ElasticsearchPassword,
		EpisodicIndex: cfg.ESEpisodicIndex,
		ArchiveIndex:  cfg.ESArchiveIndex,
		EmbeddingDims: cfg.OpenAIEmbeddingDims,
	})
	if err != nil {
		logger.Warn("elasticsearch client init failed on worker; using PG fallback", "error", err)
	}

	accountRepo := postgres.NewAccountRepository(db)
	chatRepo := postgres.NewChatRepository(db)
	agentRepo := postgres.NewAgentRepository(db)
	workingRepo := postgres.NewWorkingMemoryRepository(db)
	episodicRepo := postgres.NewEpisodicRepository(db)
	archiveRepo := postgres.NewArchiveRepository(db)
	sandboxRepo := postgres.NewSandboxRepository(db)
	mediaRepo := postgres.NewMediaRepository(db)
	mcpRepo := postgres.NewMCPRepository(db)
	auditRepo := postgres.NewAuditRepository(db)
	riskRepo := postgres.NewRiskRepository(db)

	auditSvc := audit.NewService(auditRepo, rfs, cfg.KafkaAuditTopic)
	riskSvc := risk.NewService(riskRepo, cfg.KafkaAuditTopic, cfg.KafkaRiskPolicyTopic)
	if pol, err := riskSvc.LoadInitial(ctx); err != nil {
		logger.Warn("load initial risk policy on worker failed; using default baseline", "error", err)
	} else {
		logger.Info("worker loaded active risk control policy", "version", pol.Version)
	}
	stopPolicyWatcher := startRiskPolicyWatcher(cfg, riskSvc, logger)

	accountSvc := account.NewService(accountRepo, rdb, account.Config{
		JWTSecret:  cfg.JWTSecret,
		AccessTTL:  cfg.JWTAccessTTL,
		RefreshTTL: cfg.JWTRefreshTTL,
	})
	providerSvc := BuildProviderService(db, cfg)
	runtimeSettings := newRuntimeSettingsCache(accountSvc, providerSvc, cfg)

	workingSvc := working.NewService(workingRepo, rdb)
	mediaSvc := media.NewService(mediaRepo, rfs, rdb).WithImageProcessor(visionimage.NewProcessor())
	mcpSvc := agent.NewMCPService(mcpRepo, mcp.NewClient(0), cfg.EncryptionKey)
	chatSvc := chat.NewService(chatRepo, rdb, rdb, dispatcher, dispatcher, workingSvc).
		WithDefaultModelResolver(runtimeSettings.DefaultModel).WithMediaReader(mediaSvc)

	llmClient := buildDynamicLLMClient(providerSvc, buildLLMAuditHook(auditSvc, riskSvc, logger))
	embedClient := BuildDynamicEmbeddingClient(providerSvc, accountRepo, cfg, rdb)

	var epIndex episodic.SearchIndex
	var arIndex archive.SearchIndex
	if esClient != nil {
		epIndex = esClient
		arIndex = esClient
	}
	episodicSvc := episodic.NewService(episodicRepo, epIndex, embedClient)
	visualExtractor := archive.NewUnifiedVisualExtractor(mediaSvc, visualLLMBridge{llm: llmClient}, cfg.CuratorModel, domain.ReasoningLow).
		WithModelResolver(runtimeSettings.CuratorModel)
	archiveSvc := archive.NewService(archiveRepo, arIndex, embedClient, chatTimelineBridge{chat: chatSvc}, visualExtractor)

	cubeClient := cubesandbox.NewClient(cubesandbox.Config{
		APIURL:     cfg.CubeSandboxAPIURL,
		ProxyURL:   cfg.CubeSandboxProxyURL,
		APIKey:     cfg.CubeSandboxAPIKey,
		DaemonPort: cfg.SandboxDaemonPort,
	})
	sandboxSvc := sandbox.NewService(sandboxRepo, cubeClient, cubeClient, mediaSvc, sandbox.Config{
		TemplateID:     cfg.CubeSandboxTemplateID,
		IdleTimeoutSec: int(cfg.SandboxIdleTimeout.Seconds()),
		EncryptionKey:  cfg.EncryptionKey,
		Egress: sandbox.EgressConfig{
			Socks5Addr:     cfg.SandboxEgressSocks5Addr,
			Socks5Port:     cfg.SandboxEgressSocks5Port,
			Socks5Username: cfg.SandboxEgressSocks5Username,
			Socks5Password: cfg.SandboxEgressSocks5Password,
			Socks5UDPAddr:  cfg.SandboxEgressSocks5UDPAddr,
			Socks5UDPMode:  cfg.SandboxEgressSocks5UDPMode,
			DNSMode:        cfg.SandboxEgressDNSMode,
		},
	}).WithAudit(auditSvc)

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
	curator := agent.NewMemoryCurator(
		llmClient,
		chatSvc,
		workingSvc,
		tools.NewWorkingMemoryTools(workingSvc, working.UpdatedByMemoryCurator),
		cfg.CuratorModel,
		cfg.CuratorReasoningEffort,
	).WithPhase2Memory(episodicSvc, archiveSvc, tools.NewEpisodicCuratorTools(episodicSvc)...).
		WithModelResolver(runtimeSettings.CuratorModel)

	userMeta := userMetaBridge{accounts: accountSvc}
	agentTools := []agent.Tool{
		tools.NewSendMessageTool(chatSvc, userMeta, rdb, pushClient, mediaSvc),
		tools.NewTimelineReadTool(chatSvc),
		tools.NewHotNewsTool(newsClient),
	}
	agentTools = append(agentTools, tools.NewWorkingMemoryTools(workingSvc, working.UpdatedByMainAgent)...)
	agentTools = append(agentTools, tools.NewPhase2MemoryTools(episodicSvc, archiveSvc, mediaSvc)...)
	agentTools = append(agentTools, tools.NewSandboxTools(sandboxSvc)...)
	agentTools = append(agentTools, tools.NewBrowserTool(sandboxSvc))
	if codeExecSvc != nil {
		agentTools = append(agentTools, tools.NewRunCodeTool(codeExecSvc))
	}
	agentTools = append(agentTools, tools.NewTavilyToolsWithArchive(tavilyClient, archiveSvc)...)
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
		Working:        workingSvc,
		Archive:        archiveSvc,
		UserMeta:       userMeta,
		Realtime:       rdb,
		Push:           pushClient,
		Reviewer:       reviewer,
		ToolAVC:        riskSvc,
		Audit:          auditSvc,
		Tools:          agentTools,
		DynamicTools:   mcpSvc,
	})

	proactiveSvc := proactive.NewService(
		proactiveDirectoryBridge{accounts: accountSvc, chat: chatSvc},
		newsClient,
		rdb,
		proactiveSignalerBridge{dispatcher: dispatcher},
		proactive.DefaultPolicy(),
	)

	w := sdkworker.New(tc.SDK, cfg.TemporalTaskQueue, sdkworker.Options{})
	delivtemporal.Register(w, &delivtemporal.Activities{
		Engine:         agentEngine,
		Curator:        curator,
		Signaler:       dispatcher,
		Proactive:      proactiveSvc,
		Sandbox:        sandboxSvc,
		Uploads:        mediaSvc,
		Deactivations:  chat.NewDeactivationService(chatRepo, dispatcher, sandboxSvc),
		ScheduleSource: chatRepo,
	})

	if err := dispatcher.EnsureSandboxSweepSchedule(ctx); err != nil {
		logger.Warn("ensure sandbox sweep temporal schedule failed; will retry on next restart", "error", err)
	}

	if err := dispatcher.EnsureMediaUploadSweepSchedule(ctx); err != nil {
		logger.Warn("ensure media upload sweep schedule failed; will retry on next restart", "error", err)
	}

	if err := dispatcher.EnsureDeactivationSchedule(ctx); err != nil {
		logger.Warn("ensure resource deactivation schedule failed", "error", err)
	}

	if cfg.ProactiveEnabled {
		if err := dispatcher.EnsureProactiveTickSchedule(ctx, cfg.ProactiveScanInterval); err != nil {
			logger.Warn("ensure proactive tick temporal schedule failed; will retry on next restart", "error", err)
		}
	}

	return &WorkerApp{
		Config:            cfg,
		Logger:            logger,
		DB:                db,
		Redis:             rdb,
		RustFS:            rfs,
		Temporal:          tc,
		Worker:            w,
		JSWorker:          jsWorker,
		StopPolicyWatcher: stopPolicyWatcher,
		StopTracer:        stopTracer,
	}, nil
}

// Close releases all infrastructure connections gracefully.
func (w *WorkerApp) Close(ctx context.Context) {
	if w.StopPolicyWatcher != nil {
		w.StopPolicyWatcher()
	}
	if w.Temporal != nil {
		w.Temporal.Close()
	}
	if w.JSWorker != nil {
		_ = w.JSWorker.Close()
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
