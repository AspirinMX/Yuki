package app

import (
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

// Config aggregates all validated runtime configuration for cmd/api, cmd/worker, and cmd/migrate.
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

	// Bootstrap Admin & Seed Invite Code
	BootstrapAdminEmail    string
	BootstrapAdminUsername string
	BootstrapAdminPassword string
	BootstrapInviteCode    string

	// PostgreSQL
	DatabaseURL string

	// Redis
	RedisAddr     string
	RedisPassword string
	RedisDB       int

	// Temporal
	TemporalAddress   string
	TemporalNamespace string
	TemporalTaskQueue string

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
	OpenAIEmbeddingModel    string
	OpenAIEmbeddingDims     int

	// Phase 2: Elasticsearch + Kafka KRaft
	ElasticsearchURLs     []string
	ElasticsearchUsername string
	ElasticsearchPassword string
	ESEpisodicIndex       string
	ESArchiveIndex        string
	KafkaBrokers          []string
	KafkaMemoryTopic      string
	KafkaMemoryDLQTopic   string
	KafkaConsumerGroup    string

	// Phase 2: CubeSandbox (KVM / PagetableVM)
	CubeSandboxAPIURL     string
	CubeSandboxProxyURL   string
	CubeSandboxAPIKey     string
	CubeSandboxTemplateID string
	SandboxDaemonPort     int
	SandboxIdleTimeout    time.Duration

	// Sandbox egress: upstream SOCKS5 injected into each microVM plus optional
	// external Xray gRPC API for stats and dynamic blacklist synchronization.
	SandboxEgressSocks5Addr     string
	SandboxEgressSocks5Port     int
	SandboxEgressSocks5Username string
	SandboxEgressSocks5Password string
	SandboxEgressSocks5UDPAddr  string
	SandboxEgressSocks5UDPMode  string
	SandboxEgressDNSMode        string
	XrayAPIAddr                 string

	// Optional synchronous JavaScript sandbox worker (independent Rust service).
	JSWorkerGRPCAddr     string
	JSWorkerToken        string
	JSWorkerTimeout      time.Duration
	JSWorkerMaxCodeBytes int
	AgentPTCMode         agent.PTCMode

	// Phase 2 Round 2: Audit Data Lake (ClickHouse + RustFS) & Kafka Risk Policy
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
		BootstrapInviteCode:    envString("BOOTSTRAP_INVITE_CODE", "YUKI-INIT-2026"),

		DatabaseURL: envString("DATABASE_URL", "postgres://yuki:yukipassword@localhost:5432/yuki?sslmode=disable"),

		RedisAddr:     envString("REDIS_ADDR", "localhost:6379"),
		RedisPassword: envString("REDIS_PASSWORD", ""),
		RedisDB:       envInt("REDIS_DB", 0),

		TemporalAddress:   envString("TEMPORAL_ADDRESS", "localhost:7233"),
		TemporalNamespace: envString("TEMPORAL_NAMESPACE", "default"),
		TemporalTaskQueue: envString("TEMPORAL_TASK_QUEUE", "yuki-agent-queue"),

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
		OpenAIEmbeddingModel:    envString("OPENAI_EMBEDDING_MODEL", "text-embedding-3-small"),
		OpenAIEmbeddingDims:     envInt("OPENAI_EMBEDDING_DIMENSIONS", 512),

		ElasticsearchURLs:     envCSV("ELASTICSEARCH_URLS", []string{"http://localhost:9200"}),
		ElasticsearchUsername: envString("ELASTICSEARCH_USERNAME", ""),
		ElasticsearchPassword: envString("ELASTICSEARCH_PASSWORD", ""),
		ESEpisodicIndex:       envString("ELASTICSEARCH_EPISODIC_INDEX", "yuki_episodic_v1"),
		ESArchiveIndex:        envString("ELASTICSEARCH_ARCHIVE_INDEX", "yuki_archive_v1"),
		KafkaBrokers:          envCSV("KAFKA_BROKERS", []string{"localhost:19092"}),
		KafkaMemoryTopic:      envString("KAFKA_MEMORY_TOPIC", "yuki.memory.index.v1"),
		KafkaMemoryDLQTopic:   envString("KAFKA_MEMORY_DLQ_TOPIC", "yuki.memory.index.dlq"),
		KafkaConsumerGroup:    envString("KAFKA_CONSUMER_GROUP", "yuki-memory-indexer"),

		CubeSandboxAPIURL:           strings.TrimRight(envString("CUBESANDBOX_API_URL", "http://localhost:3000"), "/"),
		CubeSandboxProxyURL:         strings.TrimRight(envString("CUBESANDBOX_PROXY_URL", "http://localhost:8088"), "/"),
		CubeSandboxAPIKey:           envString("CUBESANDBOX_API_KEY", ""),
		CubeSandboxTemplateID:       envString("CUBESANDBOX_TEMPLATE_ID", "yuki-sandbox-base-v1"),
		SandboxDaemonPort:           envInt("SANDBOX_DAEMON_PORT", 49990),
		SandboxIdleTimeout:          envDuration("SANDBOX_IDLE_TIMEOUT", 15*time.Minute),
		SandboxEgressSocks5Addr:     envString("SANDBOX_EGRESS_SOCKS5_ADDR", ""),
		SandboxEgressSocks5Port:     envInt("SANDBOX_EGRESS_SOCKS5_PORT", 1080),
		SandboxEgressSocks5Username: envRaw("SANDBOX_EGRESS_SOCKS5_USERNAME", ""),
		SandboxEgressSocks5Password: envRaw("SANDBOX_EGRESS_SOCKS5_PASSWORD", ""),
		SandboxEgressSocks5UDPAddr:  envString("SANDBOX_EGRESS_SOCKS5_UDP_ADDR", ""),
		SandboxEgressSocks5UDPMode:  envString("SANDBOX_EGRESS_SOCKS5_UDP_MODE", "udp"),
		SandboxEgressDNSMode:        envString("SANDBOX_EGRESS_DNS_MODE", "mapdns"),
		XrayAPIAddr:                 envString("XRAY_API_ADDR", ""),
		JSWorkerGRPCAddr:            strings.TrimSpace(envString("JS_WORKER_ADDR", "")),
		JSWorkerToken:               envRaw("JS_WORKER_TOKEN", ""),
		JSWorkerTimeout:             envDuration("JS_WORKER_TIMEOUT", 30*time.Second),
		JSWorkerMaxCodeBytes:        envInt("JS_WORKER_MAX_CODE_BYTES", 128*1024),
		AgentPTCMode:                agent.PTCMode(strings.TrimSpace(envString("AGENT_PTC_MODE", string(agent.PTCMixed)))),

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
		ProactiveScanInterval: envDuration("PROACTIVE_SCAN_INTERVAL", 30*time.Minute),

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
	if c.SandboxDaemonPort <= 0 || c.SandboxDaemonPort > 65535 {
		return fmt.Errorf("SANDBOX_DAEMON_PORT must be valid port, got %d", c.SandboxDaemonPort)
	}
	if err := c.validateSandboxEgress(); err != nil {
		return err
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

func (c Config) validateSandboxEgress() error {
	if c.SandboxEgressSocks5Addr != "" {
		if err := validateEgressIPv4("SANDBOX_EGRESS_SOCKS5_ADDR", c.SandboxEgressSocks5Addr); err != nil {
			return err
		}
	}
	if c.SandboxEgressSocks5UDPAddr != "" {
		if err := validateEgressIPv4("SANDBOX_EGRESS_SOCKS5_UDP_ADDR", c.SandboxEgressSocks5UDPAddr); err != nil {
			return err
		}
	}
	if c.SandboxEgressSocks5Port <= 0 || c.SandboxEgressSocks5Port > 65535 {
		return fmt.Errorf("SANDBOX_EGRESS_SOCKS5_PORT must be valid port, got %d", c.SandboxEgressSocks5Port)
	}
	switch c.SandboxEgressSocks5UDPMode {
	case "udp", "tcp":
	default:
		return fmt.Errorf("SANDBOX_EGRESS_SOCKS5_UDP_MODE must be udp or tcp, got %q", c.SandboxEgressSocks5UDPMode)
	}
	switch c.SandboxEgressDNSMode {
	case "mapdns", "system":
	default:
		return fmt.Errorf("SANDBOX_EGRESS_DNS_MODE must be mapdns or system, got %q", c.SandboxEgressDNSMode)
	}
	if c.SandboxEgressSocks5Password != "" && c.SandboxEgressSocks5Username == "" {
		return fmt.Errorf("SANDBOX_EGRESS_SOCKS5_PASSWORD requires SANDBOX_EGRESS_SOCKS5_USERNAME")
	}
	return nil
}

func validateEgressIPv4(name, raw string) error {
	addr, err := netip.ParseAddr(raw)
	if err != nil || !addr.Is4() {
		return fmt.Errorf("%s must be an IPv4 literal, got %q", name, raw)
	}
	b := addr.As4()
	if b[0] == 0 || b[0] == 127 || b[0] >= 224 {
		return fmt.Errorf("%s must not use a loopback, multicast or reserved address, got %q", name, raw)
	}
	if b[0] == 198 && (b[1] == 18 || b[1] == 19) {
		return fmt.Errorf("%s must not use the sandbox TUN/mapped-DNS range 198.18.0.0/15, got %q", name, raw)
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
