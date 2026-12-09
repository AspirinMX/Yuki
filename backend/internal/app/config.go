package app

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

// Config aggregates all validated runtime configuration for cmd/api, cmd/worker,
// cmd/pipeline, and cmd/migrate.
type Config struct {
	AppEnv             string
	LogLevel           string
	APIAddr            string
	CORSAllowedOrigins []string

	// Security & Auth
	JWTSecret     string
	JWTAccessTTL  time.Duration
	JWTRefreshTTL time.Duration
	EncryptionKey string

	// Bootstrap Admin
	BootstrapAdminEmail    string
	BootstrapAdminUsername string
	BootstrapAdminPassword string

	SMTPHost     string
	SMTPPort     int
	SMTPUsername string
	SMTPPassword string
	SMTPFrom     string

	OAuthCallbackBaseURL string
	OAuthGitHubClientID  string
	OAuthGitHubSecret    string
	OAuthLinuxDoClientID string
	OAuthLinuxDoSecret   string

	// PostgreSQL
	DatabaseURL string

	// Redis
	RedisAddr     string
	RedisPassword string
	RedisDB       int

	// Temporal
	TemporalAddress          string
	TemporalNamespace        string
	TemporalTaskQueue        string
	TemporalSummaryTaskQueue string

	// RustFS (S3-compatible)
	RustFSEndpoint       string
	RustFSPublicEndpoint string
	RustFSAccessKey      string
	RustFSSecretKey      string
	RustFSRegion         string
	RustFSBucket         string

	// OpenAI Responses API
	OpenAIAPIKey            string
	OpenAIBaseURL           string
	OpenAIDefaultModel      string
	OpenAIMaxInputTokens    int
	OpenAIMaxOutputTokens   int
	OpenAICompactRatio      float64
	OpenAIReasoningEffort   domain.ReasoningEffort
	ReviewerModel           string
	ReviewerReasoningEffort domain.ReasoningEffort
	CuratorModel            string
	CuratorReasoningEffort  domain.ReasoningEffort
	CompactModel            string
	CompactReasoningEffort  domain.ReasoningEffort
	SummaryModel            string
	SummaryReasoningEffort  domain.ReasoningEffort
	OpenAIEmbeddingModel    string
	OpenAIEmbeddingDims     int

	// Memory indexing (Elasticsearch and Kafka KRaft)
	ElasticsearchURLs     []string
	ElasticsearchUsername string
	ElasticsearchPassword string
	ESEpisodicIndex       string
	ESSummaryIndex        string
	ESContextIndex        string
	KafkaBrokers          []string
	KafkaMemoryTopic      string
	KafkaMemoryDLQTopic   string
	KafkaConsumerGroup    string

	// L3 epoch summary worker (independent Temporal task queue).
	SummaryWorkerConcurrency int
	SummaryMaxAttempts       int
	SummaryMaxSourceTokens   int
	SummaryMaxSummaryTokens  int
	SummaryReconcileInterval time.Duration

	// E2B desktop sandbox
	DesktopMaxRuntime        time.Duration
	DesktopPublicURL         string
	DesktopTemplateID        string
	E2BAPIURL                string
	E2BSandboxURL            string
	E2BAPIKey                string
	E2BDomain                string
	E2BEgressProxyAddr       string
	E2BEgressProxyUser       string
	E2BEgressProxyPass       string
	E2BEgressProxyTLS        bool
	E2BEgressProxyServerName string
	YukiMasterKey            string
	ResticBinary             string
	DesktopBackupPrefix      string
	DesktopBackupCacheDir    string

	// Optional external Xray gRPC API for stats and dynamic blacklist synchronization.
	XrayAPIAddr string

	// Optional synchronous JavaScript sandbox worker (independent Rust service).
	JSWorkerGRPCAddr     string
	JSWorkerToken        string
	JSWorkerTimeout      time.Duration
	JSWorkerMaxCodeBytes int
	AgentPTCMode         agent.PTCMode

	// Audit storage (ClickHouse and RustFS) and Kafka risk policies
	ClickHouseAddr          string
	ClickHouseDB            string
	ClickHouseUser          string
	ClickHousePassword      string
	ClickHouseEnabled       bool
	KafkaAuditTopic         string
	KafkaAuditDLQTopic      string
	KafkaAuditConsumerGroup string
	KafkaRiskPolicyTopic    string
	KafkaRiskXrayGroup      string

	// Agent Loop Policy
	AgentSoftStepWarn  int
	AgentHardStepGrace int
	AgentCoalesceMS    int
	AgentIdleTimeout   time.Duration

	// Tavily Search
	TavilyAPIKey   string
	TavilyBaseURL  string
	TavilyCacheTTL time.Duration

	// Self-Hosted NewsNow & Proactive Friend Loop
	NewsNowBaseURL        string
	NewsNowCacheTTL       time.Duration
	ProactiveEnabled      bool
	ProactiveScanInterval time.Duration

	// Expo Push Notifications
	ExpoPushEndpoint    string
	ExpoPushAccessToken string
	ExpoPushEnabled     bool

	// Telemetry
	OTELEnabled     bool
	OTELServiceName string
}

// LoadConfig loads configuration from environment variables with safe defaults and strict validation.
func LoadConfig() (Config, error) {
	cfg := Config{
		AppEnv:             envString("APP_ENV", "development"),
		LogLevel:           envString("LOG_LEVEL", "info"),
		APIAddr:            envString("API_ADDR", ":8080"),
		CORSAllowedOrigins: envCSV("CORS_ALLOWED_ORIGINS", []string{"http://localhost:3000", "http://localhost:8081"}),

		JWTSecret:     envString("JWT_SECRET", "dev-change-me-jwt-secret-at-least-32-bytes"),
		JWTAccessTTL:  envDuration("JWT_ACCESS_TTL", 15*time.Minute),
		JWTRefreshTTL: envDuration("JWT_REFRESH_TTL", 30*24*time.Hour),
		EncryptionKey: envString("ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"),

		BootstrapAdminEmail:    envString("BOOTSTRAP_ADMIN_EMAIL", "admin@yuki.local"),
		BootstrapAdminUsername: envString("BOOTSTRAP_ADMIN_USERNAME", "admin"),
		BootstrapAdminPassword: envString("BOOTSTRAP_ADMIN_PASSWORD", "changeme123456"),

		SMTPHost:     envString("SMTP_HOST", ""),
		SMTPPort:     envInt("SMTP_PORT", 587),
		SMTPUsername: envString("SMTP_USERNAME", ""),
		SMTPPassword: envString("SMTP_PASSWORD", ""),
		SMTPFrom:     envString("SMTP_FROM", "Yuki <no-reply@yuki.local>"),

		OAuthCallbackBaseURL: envString("OAUTH_CALLBACK_BASE_URL", envString("DESKTOP_VIEWER_BASE_URL", "http://localhost:8080")),
		OAuthGitHubClientID:  envString("OAUTH_GITHUB_CLIENT_ID", ""),
		OAuthGitHubSecret:    envString("OAUTH_GITHUB_CLIENT_SECRET", ""),
		OAuthLinuxDoClientID: envString("OAUTH_LINUXDO_CLIENT_ID", ""),
		OAuthLinuxDoSecret:   envString("OAUTH_LINUXDO_CLIENT_SECRET", ""),

		DatabaseURL: envString("DATABASE_URL", "postgres://yuki:yukipassword@localhost:5432/yuki?sslmode=disable"),

		RedisAddr:     envString("REDIS_ADDR", "localhost:6379"),
		RedisPassword: envString("REDIS_PASSWORD", ""),
		RedisDB:       envInt("REDIS_DB", 0),

		TemporalAddress:          envString("TEMPORAL_ADDRESS", "localhost:7233"),
		TemporalNamespace:        envString("TEMPORAL_NAMESPACE", "default"),
		TemporalTaskQueue:        envString("TEMPORAL_TASK_QUEUE", "yuki-agent-queue"),
		TemporalSummaryTaskQueue: envString("TEMPORAL_SUMMARY_TASK_QUEUE", "yuki-summary-queue"),

		RustFSEndpoint:       envString("RUSTFS_ENDPOINT", "http://localhost:9000"),
		RustFSPublicEndpoint: envString("RUSTFS_PUBLIC_ENDPOINT", envString("RUSTFS_ENDPOINT", "http://localhost:9000")),
		RustFSAccessKey:      envString("RUSTFS_ACCESS_KEY", "rustfsadmin"),
		RustFSSecretKey:      envString("RUSTFS_SECRET_KEY", "rustfsadmin"),
		RustFSRegion:         envString("RUSTFS_REGION", "us-east-1"),
		RustFSBucket:         envString("RUSTFS_BUCKET", "yuki-media"),

		OpenAIAPIKey:            envString("OPENAI_API_KEY", ""),
		OpenAIBaseURL:           strings.TrimRight(envString("OPENAI_BASE_URL", "https://api.openai.com/v1"), "/"),
		OpenAIDefaultModel:      envString("OPENAI_DEFAULT_MODEL", domain.DefaultModelName),
		OpenAIMaxInputTokens:    envInt("OPENAI_MAX_INPUT_TOKENS", domain.AstraMaxInputTokens),
		OpenAIMaxOutputTokens:   envInt("OPENAI_MAX_OUTPUT_TOKENS", domain.AstraMaxOutputTokens),
		OpenAICompactRatio:      envFloat("OPENAI_COMPACT_RATIO", domain.DefaultCompactRatio),
		OpenAIReasoningEffort:   domain.ReasoningEffort(envString("OPENAI_REASONING_EFFORT", string(domain.ReasoningMedium))),
		ReviewerModel:           envString("OPENAI_REVIEWER_MODEL", domain.DefaultModelName),
		ReviewerReasoningEffort: domain.ReasoningEffort(envString("OPENAI_REVIEWER_REASONING_EFFORT", string(domain.ReasoningLow))),
		CuratorModel:            envString("OPENAI_CURATOR_MODEL", domain.DefaultModelName),
		CuratorReasoningEffort:  domain.ReasoningEffort(envString("OPENAI_CURATOR_REASONING_EFFORT", string(domain.ReasoningLow))),
		CompactModel:            envString("OPENAI_COMPACT_MODEL", domain.DefaultModelName),
		CompactReasoningEffort:  domain.ReasoningEffort(envString("OPENAI_COMPACT_REASONING_EFFORT", string(domain.ReasoningLow))),
		SummaryModel:            envString("OPENAI_SUMMARY_MODEL", domain.DefaultModelName),
		SummaryReasoningEffort:  domain.ReasoningEffort(envString("OPENAI_SUMMARY_REASONING_EFFORT", string(domain.ReasoningLow))),
		OpenAIEmbeddingModel:    envString("OPENAI_EMBEDDING_MODEL", "text-embedding-3-small"),
		OpenAIEmbeddingDims:     envInt("OPENAI_EMBEDDING_DIMENSIONS", 512),

		ElasticsearchURLs:     envCSV("ELASTICSEARCH_URLS", []string{"http://localhost:9200"}),
		ElasticsearchUsername: envString("ELASTICSEARCH_USERNAME", ""),
		ElasticsearchPassword: envString("ELASTICSEARCH_PASSWORD", ""),
		ESEpisodicIndex:       envString("ELASTICSEARCH_EPISODIC_INDEX", "yuki_episodic_v1"),
		ESSummaryIndex:        envString("ELASTICSEARCH_SUMMARY_INDEX", "yuki_summary_chunks_v1"),
		ESContextIndex:        envString("ELASTICSEARCH_CONTEXT_INDEX", "yuki_context_items_v1"),
		KafkaBrokers:          envCSV("KAFKA_BROKERS", []string{"localhost:19092"}),
		KafkaMemoryTopic:      envString("KAFKA_MEMORY_TOPIC", "yuki.memory.index.v1"),
		KafkaMemoryDLQTopic:   envString("KAFKA_MEMORY_DLQ_TOPIC", "yuki.memory.index.dlq"),
		KafkaConsumerGroup:    envString("KAFKA_CONSUMER_GROUP", "yuki-memory-indexer"),

		SummaryWorkerConcurrency: envInt("SUMMARY_WORKER_CONCURRENCY", 2),
		SummaryMaxAttempts:       envInt("SUMMARY_MAX_ATTEMPTS", 3),
		SummaryMaxSourceTokens:   envInt("SUMMARY_MAX_SOURCE_TOKENS", 60000),
		SummaryMaxSummaryTokens:  envInt("SUMMARY_MAX_SUMMARY_TOKENS", 8192),
		SummaryReconcileInterval: envDuration("SUMMARY_RECONCILE_INTERVAL", 30*time.Second),

		DesktopMaxRuntime:        envDuration("DESKTOP_MAX_RUNTIME", 15*time.Minute),
		DesktopPublicURL:         strings.TrimRight(envString("DESKTOP_PUBLIC_URL", "http://localhost:8080"), "/"),
		DesktopTemplateID:        envString("E2B_TEMPLATE_ID", "yuki-desktop-v2"),
		E2BAPIURL:                envString("E2B_API_URL", "https://api.e2b.app"),
		E2BSandboxURL:            envString("E2B_SANDBOX_URL", "https://sandbox.e2b.app"),
		E2BAPIKey:                envString("E2B_API_KEY", ""),
		E2BDomain:                envString("E2B_DOMAIN", "e2b.app"),
		E2BEgressProxyAddr:       envString("E2B_EGRESS_PROXY_ADDR", ""),
		E2BEgressProxyUser:       envString("E2B_EGRESS_PROXY_USER", ""),
		E2BEgressProxyPass:       envRaw("E2B_EGRESS_PROXY_PASS", ""),
		E2BEgressProxyTLS:        envBool("E2B_EGRESS_PROXY_TLS", false),
		E2BEgressProxyServerName: envString("E2B_EGRESS_PROXY_SERVER_NAME", ""),
		YukiMasterKey:            envRaw("YUKI_MASTER_KEY", ""),
		ResticBinary:             envString("RESTIC_BIN", "restic"),
		DesktopBackupPrefix:      envString("DESKTOP_BACKUP_PREFIX", "desktop-backups"),
		DesktopBackupCacheDir:    envString("DESKTOP_BACKUP_CACHE_DIR", "/tmp/yuki-restic-cache"),
		XrayAPIAddr:              envString("XRAY_API_ADDR", ""),
		JSWorkerGRPCAddr:         strings.TrimSpace(envString("JS_WORKER_ADDR", "")),
		JSWorkerToken:            envRaw("JS_WORKER_TOKEN", ""),
		JSWorkerTimeout:          envDuration("JS_WORKER_TIMEOUT", 30*time.Second),
		JSWorkerMaxCodeBytes:     envInt("JS_WORKER_MAX_CODE_BYTES", 128*1024),
		AgentPTCMode:             agent.PTCMode(strings.TrimSpace(envString("AGENT_PTC_MODE", string(agent.PTCMixed)))),

		ClickHouseAddr:          envString("CLICKHOUSE_ADDR", "localhost:9002"),
		ClickHouseDB:            envString("CLICKHOUSE_DB", "yuki_audit"),
		ClickHouseUser:          envString("CLICKHOUSE_USER", "yuki"),
		ClickHousePassword:      envString("CLICKHOUSE_PASSWORD", "yukipassword"),
		ClickHouseEnabled:       envBool("CLICKHOUSE_ENABLED", true),
		KafkaAuditTopic:         envString("KAFKA_AUDIT_TOPIC", "yuki.audit.events.v1"),
		KafkaAuditDLQTopic:      envString("KAFKA_AUDIT_DLQ_TOPIC", "yuki.audit.events.dlq"),
		KafkaAuditConsumerGroup: envString("KAFKA_AUDIT_CONSUMER_GROUP", "yuki-audit-sink"),
		KafkaRiskPolicyTopic:    envString("KAFKA_RISK_POLICY_TOPIC", "yuki.risk.policy.v1"),
		KafkaRiskXrayGroup:      envString("KAFKA_RISK_XRAY_GROUP", "yuki-risk-xray-sync"),

		AgentSoftStepWarn:  envInt("AGENT_SOFT_STEP_WARN", domain.DefaultSoftStepWarn),
		AgentHardStepGrace: envInt("AGENT_HARD_STEP_GRACE", domain.DefaultHardStepGrace),
		AgentCoalesceMS:    envInt("AGENT_COALESCE_MS", domain.DefaultCoalesceMS),
		AgentIdleTimeout:   envDuration("AGENT_IDLE_TIMEOUT", 15*time.Minute),

		TavilyAPIKey:   envString("TAVILY_API_KEY", ""),
		TavilyBaseURL:  strings.TrimRight(envString("TAVILY_BASE_URL", "https://api.tavily.com"), "/"),
		TavilyCacheTTL: envDuration("TAVILY_CACHE_TTL", 10*time.Minute),

		NewsNowBaseURL:        strings.TrimRight(envString("NEWSNOW_BASE_URL", "http://localhost:4444"), "/"),
		NewsNowCacheTTL:       envDuration("NEWSNOW_CACHE_TTL", 20*time.Minute),
		ProactiveEnabled:      envBool("PROACTIVE_ENABLED", true),
		ProactiveScanInterval: envDuration("PROACTIVE_SCAN_INTERVAL", 10*time.Minute),

		ExpoPushEndpoint:    envString("EXPO_PUSH_ENDPOINT", "https://exp.host/--/api/v2/push/send"),
		ExpoPushAccessToken: envString("EXPO_PUSH_ACCESS_TOKEN", ""),
		ExpoPushEnabled:     envBool("EXPO_PUSH_ENABLED", false),

		OTELEnabled:     envBool("OTEL_ENABLED", false),
		OTELServiceName: envString("OTEL_SERVICE_NAME", "yuki-backend"),
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate enforces all platform invariants on configuration values.
func (c Config) Validate() error {
	if c.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	if len(c.JWTSecret) < 16 {
		return fmt.Errorf("JWT_SECRET must be at least 16 bytes")
	}
	if err := domain.ValidateModelLimits(c.OpenAIMaxInputTokens, c.OpenAIMaxOutputTokens, c.OpenAICompactRatio); err != nil {
		return err
	}
	for name, eff := range map[string]domain.ReasoningEffort{
		"OPENAI_REASONING_EFFORT":          c.OpenAIReasoningEffort,
		"OPENAI_REVIEWER_REASONING_EFFORT": c.ReviewerReasoningEffort,
		"OPENAI_CURATOR_REASONING_EFFORT":  c.CuratorReasoningEffort,
		"OPENAI_COMPACT_REASONING_EFFORT":  c.CompactReasoningEffort,
		"OPENAI_SUMMARY_REASONING_EFFORT":  c.SummaryReasoningEffort,
	} {
		if err := eff.Validate(); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	if c.AgentSoftStepWarn <= 0 {
		return fmt.Errorf("AGENT_SOFT_STEP_WARN must be positive, got %d", c.AgentSoftStepWarn)
	}
	if c.AgentHardStepGrace <= 0 {
		return fmt.Errorf("AGENT_HARD_STEP_GRACE must be positive, got %d", c.AgentHardStepGrace)
	}
	if c.AgentCoalesceMS < 0 {
		return fmt.Errorf("AGENT_COALESCE_MS must be non-negative, got %d", c.AgentCoalesceMS)
	}
	if c.OpenAIEmbeddingDims <= 0 {
		return fmt.Errorf("OPENAI_EMBEDDING_DIMENSIONS must be positive, got %d", c.OpenAIEmbeddingDims)
	}
	if strings.TrimSpace(c.TemporalSummaryTaskQueue) == "" {
		return fmt.Errorf("TEMPORAL_SUMMARY_TASK_QUEUE is required")
	}
	if c.SummaryWorkerConcurrency <= 0 {
		return fmt.Errorf("SUMMARY_WORKER_CONCURRENCY must be positive, got %d", c.SummaryWorkerConcurrency)
	}
	if c.SummaryMaxAttempts <= 0 {
		return fmt.Errorf("SUMMARY_MAX_ATTEMPTS must be positive, got %d", c.SummaryMaxAttempts)
	}
	if c.SummaryMaxSourceTokens <= 0 {
		return fmt.Errorf("SUMMARY_MAX_SOURCE_TOKENS must be positive, got %d", c.SummaryMaxSourceTokens)
	}
	if c.SummaryMaxSummaryTokens <= 0 {
		return fmt.Errorf("SUMMARY_MAX_SUMMARY_TOKENS must be positive, got %d", c.SummaryMaxSummaryTokens)
	}
	if c.SummaryReconcileInterval <= 0 {
		return fmt.Errorf("SUMMARY_RECONCILE_INTERVAL must be positive, got %s", c.SummaryReconcileInterval)
	}
	if c.DesktopMaxRuntime < time.Minute || c.DesktopMaxRuntime > time.Hour {
		return fmt.Errorf("DESKTOP_MAX_RUNTIME must be between 1m and 1h, got %s", c.DesktopMaxRuntime)
	}
	if c.E2BAPIKey != "" {
		if strings.TrimSpace(c.DesktopTemplateID) == "" {
			return fmt.Errorf("E2B_TEMPLATE_ID is required when E2B_API_KEY is set")
		}
		master := strings.TrimSpace(c.YukiMasterKey)
		decoded, b64Err := base64.StdEncoding.DecodeString(master)
		if b64Err != nil || len(decoded) != 32 {
			decoded, hexErr := hex.DecodeString(master)
			if hexErr != nil || len(decoded) != 32 {
				return fmt.Errorf("YUKI_MASTER_KEY must be 32-byte base64 or hex when E2B_API_KEY is set")
			}
		}
	}
	switch c.AgentPTCMode {
	case "", agent.PTCOff, agent.PTCMixed:
	case agent.PTCOnly:
		if c.JSWorkerGRPCAddr == "" {
			return fmt.Errorf("JS_WORKER_ADDR is required when AGENT_PTC_MODE=only")
		}
	default:
		return fmt.Errorf("AGENT_PTC_MODE must be off, mixed, or only")
	}
	if c.JSWorkerGRPCAddr != "" {
		if strings.TrimSpace(c.JSWorkerToken) == "" {
			return fmt.Errorf("JS_WORKER_TOKEN is required when JS_WORKER_ADDR is set")
		}
		if c.JSWorkerTimeout < time.Second || c.JSWorkerTimeout > 30*time.Second {
			return fmt.Errorf("JS_WORKER_TIMEOUT must be between 1s and 30s, got %s", c.JSWorkerTimeout)
		}
		if c.JSWorkerMaxCodeBytes < 1024 || c.JSWorkerMaxCodeBytes > 128*1024 {
			return fmt.Errorf("JS_WORKER_MAX_CODE_BYTES must be between 1024 and 131072, got %d", c.JSWorkerMaxCodeBytes)
		}
	}
	return nil
}

func envString(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

// envRaw preserves the exact value for credentials that may contain
// leading, trailing or internal spaces.
func envRaw(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return n
}

func envFloat(key string, fallback float64) float64 {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return fallback
	}
	return f
}

func envBool(key string, fallback bool) bool {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	b, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return b
}

func envDuration(key string, fallback time.Duration) time.Duration {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return d
}

func envCSV(key string, fallback []string) []string {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
