package app

import (
	"context"
	"fmt"
	"log/slog"

	sdkworker "go.temporal.io/sdk/worker"

	"github.com/AspirinMX/yuki/internal/adapter/creditllm"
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
	"github.com/AspirinMX/yuki/internal/adapter/xray"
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
	"github.com/AspirinMX/yuki/internal/core/proactive"
	"github.com/AspirinMX/yuki/internal/core/risk"
	delivtemporal "github.com/AspirinMX/yuki/internal/delivery/temporal"
)

// WorkerApp holds wired dependencies for cmd/worker.
type WorkerApp struct {
	Config               Config
	Logger               *slog.Logger
	DB                   *postgres.DB
	Redis                *redis.Client
	RustFS               *rustfs.Store
	Temporal             *temporal.Client
	Workers              []sdkworker.Worker
	WorkerQueues         []string
	SummaryRepo          *postgres.SummaryRepository
	JSWorker             *jsworker.Client
	XrayClient           *xray.Client
	stopMessageDispatch  func()
	stopSummaryReconcile func()
	stopMemoryIndexer    func()
	stopAuditArchive     func()
	StopPolicyWatcher    func()
	StopTracer           func(context.Context) error
}

// BuildWorker constructs and wires the Temporal workers hosted by cmd/worker:
// the agent queue and the asynchronous L3 summary queue.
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
		SummaryIndex:  cfg.ESSummaryIndex,
		ContextIndex:  cfg.ESContextIndex,
		EmbeddingDims: cfg.OpenAIEmbeddingDims,
	})
	if err != nil {
		logger.Warn("elasticsearch client init failed on worker; using PG fallback", "error", err)
	}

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

	auditSvc := audit.NewService(auditRepo, rfs)
	riskSvc := risk.NewService(riskRepo, rdb)
	if pol, err := riskSvc.LoadInitial(ctx); err != nil {
		logger.Warn("load initial risk policy on worker failed; using default baseline", "error", err)
	} else {
		logger.Info("worker loaded active risk control policy", "version", pol.Version)
	}

	var xrayClient *xray.Client
	if cfg.XrayAPIAddr != "" {
		xc, dialErr := xray.Dial(cfg.XrayAPIAddr)
		if dialErr != nil {
			logger.Warn("dial xray grpc api failed; egress collector & policy sync disabled", "addr", cfg.XrayAPIAddr, "error", dialErr)
		} else {
			xrayClient = xc
			activePol := riskSvc.CurrentPolicy()
			if err := xrayClient.ApplyEgressPolicy(ctx, activePol.Spec.SandboxEgress); err != nil {
				logger.Warn("initial xray egress policy sync failed", "version", activePol.Version, "error", err)
			} else {
				logger.Info("synced initial risk policy to external xray", "version", activePol.Version)
			}
		}
	}

	var onRiskPolicyApplied func(context.Context, risk.Policy)
	if xrayClient != nil {
		onRiskPolicyApplied = func(callCtx context.Context, pol risk.Policy) {
			if err := xrayClient.ApplyEgressPolicy(callCtx, pol.Spec.SandboxEgress); err != nil {
				logger.Warn("sync risk policy to xray failed", "version", pol.Version, "error", err)
				return
			}
			logger.Info("applied dynamic sandbox egress policy to external xray",
				"version", pol.Version,
				"blocked_domains", len(pol.Spec.SandboxEgress.BlockedDomains),
				"blocked_ips", len(pol.Spec.SandboxEgress.BlockedIPs))
		}
	}
	stopPolicyWatcher := startRiskPolicyWatcher(rdb, riskSvc, logger, onRiskPolicyApplied)

	accountSvc := account.NewService(accountRepo, rdb, account.Config{
		JWTSecret:     cfg.JWTSecret,
		EncryptionKey: cfg.EncryptionKey,
		AccessTTL:     cfg.JWTAccessTTL,
		RefreshTTL:    cfg.JWTRefreshTTL,
	})
	providerSvc := BuildProviderService(db, cfg)
	creditSvc := credit.NewService(creditRepo)
	mediaSvc := media.NewService(mediaRepo, rfs, rdb).WithImageProcessor(visionimage.NewProcessor())
	desktopSvc := buildDesktopService(cfg, db, creditSvc, mediaSvc, logger)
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
	curator := agent.NewMemoryCurator(
		llmClient,
		chatSvc,
		coreSvc,
		tools.NewCoreMemoryTools(coreSvc, core.UpdatedByMemoryCurator),
		cfg.CuratorModel,
		cfg.CuratorReasoningEffort,
	).WithLongTermMemory(episodicSvc, tools.NewEpisodicCuratorTools(episodicSvc)...).
		WithModelResolver(runtimeSettings.CuratorModel)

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
		Desktop:        desktopSvc,
		Credit:         creditSvc,
		Uploads:        mediaSvc,
		Deactivations:  chat.NewDeactivationService(chatRepo, dispatcher, desktopSvc),
		ScheduleSource: chatRepo,
	})

	workers := []sdkworker.Worker{w}
	workerQueues := []string{cfg.TemporalTaskQueue}
	summaryRuntime, err := newSummaryWorkerRuntime(db, tc, cfg, logger)
	if err != nil {
		if stopPolicyWatcher != nil {
			stopPolicyWatcher()
		}
		if jsWorker != nil {
			_ = jsWorker.Close()
		}
		tc.Close()
		_ = rdb.Close()
		db.Close()
		_ = stopTracer(ctx)
		return nil, fmt.Errorf("init summary worker: %w", err)
	}
	workers = append(workers, summaryRuntime.Worker)
	workerQueues = append(workerQueues, cfg.TemporalSummaryTaskQueue)
	logger.Info("embedded L3 summary worker", "task_queue", cfg.TemporalSummaryTaskQueue, "concurrency", cfg.SummaryWorkerConcurrency)

	if desktopSvc != nil {
		if err := dispatcher.EnsureDesktopSweepSchedule(ctx); err != nil {
			logger.Warn("ensure desktop sweep temporal schedule failed; will retry on next restart", "error", err)
		}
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

	outboxRepo := postgres.NewOutboxRepository(db)

	return &WorkerApp{
		Config:               cfg,
		Logger:               logger,
		DB:                   db,
		Redis:                rdb,
		RustFS:               rfs,
		Temporal:             tc,
		Workers:              workers,
		WorkerQueues:         workerQueues,
		SummaryRepo:          summaryRuntime.SummaryRepo,
		JSWorker:             jsWorker,
		XrayClient:           xrayClient,
		stopMessageDispatch:  startMessageDispatch(ctx, chatRepo, dispatcher, logger),
		stopSummaryReconcile: summaryRuntime.stopReconcile,
		stopMemoryIndexer:    startMemoryIndexerLoop(ctx, outboxRepo, esClient, embedClient, logger),
		stopAuditArchive:     startAuditArchiveLoop(ctx, outboxRepo, rfs, xrayClient, logger),
		StopPolicyWatcher:    stopPolicyWatcher,
		StopTracer:           stopTracer,
	}, nil
}

// Run hosts the agent and summary Temporal workers until the context is
// cancelled or either worker fails.
func (w *WorkerApp) Run(ctx context.Context) error {
	return runTemporalWorkers(ctx, w.Logger, w.Workers, w.WorkerQueues)
}

// Close releases all infrastructure connections gracefully.
func (w *WorkerApp) Close(ctx context.Context) {
	if w.stopMemoryIndexer != nil {
		w.stopMemoryIndexer()
	}
	if w.stopAuditArchive != nil {
		w.stopAuditArchive()
	}
	if w.stopSummaryReconcile != nil {
		w.stopSummaryReconcile()
	}
	if w.stopMessageDispatch != nil {
		w.stopMessageDispatch()
	}
	if w.StopPolicyWatcher != nil {
		w.StopPolicyWatcher()
	}
	if w.XrayClient != nil {
		_ = w.XrayClient.Close()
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
