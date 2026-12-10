export type AdminRole = 'super_admin' | 'admin';
export type UserStatus = 'active' | 'suspended';

export type ReasoningEffort = 'none' | 'low' | 'medium' | 'high' | 'xhigh' | 'max';
export type ReviewPolicy = 'default' | 'strict';
export type RunTriggerType = 'user_message' | 'schedule' | 'webhook';
export type RunStatus =
  | 'running'
  | 'completed'
  | 'force_stopped'
  | 'failed'
  | 'cancelled'
  | 'insufficient_credits';
export type ToolCallStatus = 'running' | 'succeeded' | 'failed' | 'blocked_by_reviewer';
export type ReviewDecision = 'skipped' | 'allow' | 'deny';
export type AuditSeverity = 'info' | 'warn' | 'high' | 'critical';
export type AuditOutcome = 'success' | 'denied' | 'failure';
export type AuditActorType = 'user' | 'admin' | 'agent' | 'sandbox' | 'system';

export interface UserSettings {
  timezone?: string;
  locale?: string;
}

export interface User {
  id: string;
  email: string;
  username: string;
  display_name: string;
  avatar_asset_id?: string | null;
  status: UserStatus;
  settings?: UserSettings;
  created_at: string;
  updated_at: string;
}

export interface AdminAccount {
  id: string;
  email: string;
  username: string;
  display_name: string;
  role: AdminRole;
  status: UserStatus;
  totp_enabled?: boolean;
  created_at: string;
  updated_at: string;
}

export interface AdminSessionItem {
  id: string;
  admin_id: string;
  device_id: string;
  device_name: string;
  ip_address?: string;
  user_agent?: string;
  expires_at: string;
  last_seen_at: string;
  created_at: string;
  is_current?: boolean;
}

export interface TOTPSetupResult {
  secret: string;
  otpauth_uri: string;
}

export interface AuthTokens {
  access_token: string;
  refresh_token: string;
  expires_at: string;
  user: User;
}

export interface AdminAuthTokens {
  access_token?: string;
  refresh_token?: string;
  expires_at?: string;
  admin: AdminAccount;
  mfa_required?: boolean;
  mfa_token?: string;
}

export interface AdminOverview {
  total_users: number;
  active_users: number;
  total_balance_usd_micros: number;
  frozen_credit_accounts: number;
  total_assistants: number;
  running_loops: number;
  force_stopped_runs: number;
  reviewed_denied_tools: number;
  avg_cache_hit_ratio: number;
}

export interface CreditAccount {
  user_id: string;
  username?: string;
  email?: string;
  balance_usd_micros: number;
  reserved_usd_micros: number;
  available_usd_micros: number;
  status: 'active' | 'frozen';
  frozen_reason?: string;
  frozen_at?: string;
  updated_at: string;
}

export interface CreditLedgerEntry {
  id: number;
  user_id: string;
  delta_usd_micros: number;
  balance_after_usd_micros: number;
  kind: 'grant' | 'usage' | 'adjustment' | 'reversal';
  reason: string;
  actor_id?: string;
  reference_type?: string;
  reference_id?: string;
  reverses_entry_id?: number;
  idempotency_key: string;
  created_at: string;
}

export interface CreditPriceBook {
  id: string;
  version: number;
  status: 'draft' | 'active' | 'retired';
  effective_from: string;
  created_by?: string | null;
  created_at: string;
}

export interface CreditPrice {
  id: string;
  price_book_id: string;
  product_key: string;
  meter: string;
  dimensions: Record<string, string>;
  unit_size: number;
  usd_micros_per_unit: number;
}

export interface CreditPriceInput {
  product_key: string;
  meter: string;
  dimensions?: Record<string, string>;
  unit_size: number;
  usd_micros_per_unit?: number;
  usd_per_unit?: number | string;
}

export interface ModelConfig {
  max_input_tokens: number;
  max_output_tokens: number;
  compact_ratio: number;
  reasoning_effort: ReasoningEffort;
  soft_step_warn: number;
  hard_step_grace: number;
  coalesce_ms: number;
}

export interface ToolConfig {
  tavily_enabled: boolean;
  mcp_ids: string[];
  review_policy: ReviewPolicy;
}

export interface AssistantTemplate {
  id: string;
  name: string;
  avatar_url: string;
  bio: string;
  system_prompt: string;
  default_model_name: string;
  default_model_config: ModelConfig;
  default_tool_config: ToolConfig;
  sort_order: number;
  created_at: string;
  updated_at: string;
}

export interface AssistantTemplateInput {
  name: string;
  avatar_url: string;
  bio: string;
  system_prompt: string;
  default_model_name: string;
  default_model_config: ModelConfig;
  default_tool_config: ToolConfig;
  sort_order: number;
}

export interface AgentRun {
  id: string;
  user_id: string;
  assistant_id: string;
  workflow_id: string;
  trigger_type: RunTriggerType | string;
  status: RunStatus | string;
  total_steps: number;
  soft_warned_at?: number | null;
  last_input_tokens: number;
  last_cached_tokens: number;
  last_output_tokens: number;
  error_info?: unknown;
  started_at: string;
  finished_at?: string | null;
}

export interface SystemReminderRecord {
  id: string;
  user_id: string;
  assistant_id: string;
  run_id?: string | null;
  epoch: number;
  step_no: number;
  trigger_kinds: string[];
  core_rev_from?: number | null;
  core_rev_to?: number | null;
  schedule_ids?: string[];
  user_msg_seqs?: number[];
  rendered_content: string;
  created_at: string;
}

export interface ToolCallRecord {
  id: string;
  user_id: string;
  assistant_id: string;
  run_id?: string | null;
  epoch: number;
  step_no: number;
  provider_call_id: string;
  tool_name: string;
  arguments?: unknown;
  status: ToolCallStatus | string;
  review_decision: ReviewDecision | string;
  review_reason: string;
  output_content: string;
  sent_message_id?: string | null;
  duration_ms: number;
  started_at: string;
  finished_at?: string | null;
}

export interface RunTrace {
  run: AgentRun;
  system_reminders: SystemReminderRecord[];
  tool_calls: ToolCallRecord[];
}

export interface ToolAVCConfig {
  denied_tools: string[];
  review_required_tools: string[];
  max_calls_per_run: number;
  blocked_arg_patterns: string[];
}

export interface SandboxEgressConfig {
  blocked_domains: string[];
  blocked_ips: string[];
  blocked_ports: string[];
  block_bittorrent: boolean;
  allowed_rustfs_hosts: string[];
}

export interface LLMAuditConfig {
  capture_raw_request: boolean;
  strip_base64: boolean;
}

export interface UserRiskOverride {
  disable_sandbox?: boolean;
  denied_tools?: string[];
  review_required_tools?: string[];
  max_calls_per_run?: number | null;
}

export interface RiskPolicySpec {
  tool_avc: ToolAVCConfig;
  sandbox_egress: SandboxEgressConfig;
  llm_audit: LLMAuditConfig;
  user_overrides?: Record<string, UserRiskOverride>;
}

export interface RiskPolicy {
  version: number;
  active: boolean;
  spec: RiskPolicySpec;
  note: string;
  created_by?: string | null;
  created_at: string;
}

export interface AuditEvent {
  seq?: number;
  event_id: string;
  ts: string;
  category: string;
  action: string;
  severity: AuditSeverity | string;
  outcome: AuditOutcome | string;
  actor_type: AuditActorType | string;
  actor_id: string;
  target_user_id?: string;
  assistant_id?: string;
  run_id?: string;
  sandbox_id?: string;
  resource_type?: string;
  resource_id?: string;
  request_id?: string;
  trace_id?: string;
  ip?: string;
  user_agent?: string;
  payload_ref?: string;
  payload_sha256?: string;
  payload_bytes?: number;
  metadata?: Record<string, unknown>;
  prev_hash?: string;
  event_hash?: string;
}

export interface SystemSettingsMap {
  default_model?: string;
  default_reasoning_effort?: ReasoningEffort;
  reviewer_model?: string;
  reviewer_reasoning_effort?: ReasoningEffort;
  curator_model?: string;
  curator_reasoning_effort?: ReasoningEffort;
  compact_model?: string;
  compact_reasoning_effort?: ReasoningEffort;
  summary_model?: string;
  summary_reasoning_effort?: ReasoningEffort;
  embedding_model?: string;
  max_input_tokens?: number;
  max_output_tokens?: number;
  compact_ratio?: number;
  soft_step_warn?: number;
  hard_step_grace?: number;
  coalesce_ms?: number;
  [key: string]: unknown;
}

export type ProviderCategory = 'llm' | 'search';
export type ProviderDriver = 'openai_responses' | 'tavily';
export type ProviderModelType = 'chat' | 'embedding';

export interface ProviderExtraConfig {
  timeout_seconds?: number;
  cache_ttl_seconds?: number;
}

export interface ProviderModel {
  id: string;
  provider_id: string;
  provider_name?: string;
  model_id: string;
  display_name: string;
  model_type: ProviderModelType;
  max_input_tokens: number;
  max_output_tokens: number;
  embedding_dimensions: number;
  supports_reasoning: boolean;
  supports_vision: boolean;
  default_reasoning_effort: ReasoningEffort;
  is_default: boolean;
  enabled: boolean;
  sort_order: number;
  created_at: string;
  updated_at: string;
}

export interface ProviderItem {
  id: string;
  name: string;
  category: ProviderCategory;
  driver: ProviderDriver;
  base_url: string;
  has_api_key: boolean;
  api_key_hint: string;
  extra_config: ProviderExtraConfig;
  is_default: boolean;
  enabled: boolean;
  models?: ProviderModel[];
  created_at: string;
  updated_at: string;
}

export interface CreateProviderPayload {
  name: string;
  category: ProviderCategory;
  driver: ProviderDriver;
  base_url: string;
  api_key?: string;
  extra_config?: ProviderExtraConfig;
  is_default?: boolean;
  enabled?: boolean;
}

export interface UpdateProviderPayload {
  name?: string;
  base_url?: string;
  api_key?: string;
  clear_api_key?: boolean;
  extra_config?: ProviderExtraConfig;
  is_default?: boolean;
  enabled?: boolean;
}

export interface CreateModelPayload {
  provider_id: string;
  model_id: string;
  display_name: string;
  model_type: ProviderModelType;
  max_input_tokens?: number;
  max_output_tokens?: number;
  embedding_dimensions?: number;
  supports_reasoning?: boolean;
  supports_vision?: boolean;
  default_reasoning_effort?: ReasoningEffort;
  is_default?: boolean;
  enabled?: boolean;
  sort_order?: number;
}

export interface UpdateModelPayload {
  provider_id?: string;
  model_id?: string;
  display_name?: string;
  model_type?: ProviderModelType;
  max_input_tokens?: number;
  max_output_tokens?: number;
  embedding_dimensions?: number;
  supports_reasoning?: boolean;
  supports_vision?: boolean;
  default_reasoning_effort?: ReasoningEffort;
  is_default?: boolean;
  enabled?: boolean;
  sort_order?: number;
}

export interface AdminDesktop {
  user_display: string;
  username: string;
  assistant_name: string;
  template_id: string;
  status: string;
  error_message?: string;
  last_started_at?: string | null;
  paused_at?: string | null;
  last_backup_at?: string | null;
  created_at: string;
}

export interface TestProviderResult {
  ok: boolean;
  latency_ms: number;
  message: string;
  models_found?: number;
}

export interface AdminWebhook {
  id: string;
  user_id: string;
  user_email: string;
  username: string;
  user_display_name: string;
  assistant_id: string;
  assistant_name: string;
  name: string;
  description: string;
  token_prefix: string;
  enabled: boolean;
  disabled_by_admin: boolean;
  trigger_count: number;
  last_triggered_at?: string | null;
  last_status: string;
  last_error?: string;
  created_at: string;
  updated_at: string;
}
