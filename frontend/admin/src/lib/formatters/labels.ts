import type { ReasoningEffort } from '@/lib/types/admin';

export interface BadgeMeta {
  label: string;
  color: string;
}

export const ROLE_META: Record<string, BadgeMeta> = {
  super_admin: { label: '超级管理员', color: 'purple' },
  admin: { label: '管理员', color: 'arcoblue' },
  user: { label: '普通用户', color: 'gray' },
};

export const USER_STATUS_META: Record<string, BadgeMeta> = {
  active: { label: '正常', color: 'green' },
  suspended: { label: '已停用', color: 'red' },
};

export const REASONING_EFFORT_OPTIONS: { value: ReasoningEffort; label: string }[] = [
  { value: 'none', label: '关闭' },
  { value: 'low', label: '轻度' },
  { value: 'medium', label: '标准' },
  { value: 'high', label: '深度' },
  { value: 'xhigh', label: '极深' },
  { value: 'max', label: '最高' },
];

export const REASONING_EFFORT_LABEL: Record<string, string> = Object.fromEntries(
  REASONING_EFFORT_OPTIONS.map((item) => [item.value, item.label]),
);

export const REVIEW_POLICY_OPTIONS = [
  { value: 'default', label: '标准审核' },
  { value: 'strict', label: '严格审核' },
] as const;

export const REVIEW_POLICY_LABEL: Record<string, string> = {
  default: '标准审核',
  strict: '严格审核',
};

export const RUN_TRIGGER_META: Record<string, BadgeMeta> = {
  user_message: { label: '用户消息', color: 'arcoblue' },
  schedule: { label: '定时触发', color: 'purple' },
  webhook: { label: 'Webhook 触发', color: 'cyan' },
};

export const RUN_STATUS_META: Record<string, BadgeMeta> = {
  running: { label: '运行中', color: 'arcoblue' },
  completed: { label: '已完成', color: 'green' },
  force_stopped: { label: '超步强停', color: 'orange' },
  insufficient_credits: { label: '额度不足', color: 'red' },
  failed: { label: '执行失败', color: 'red' },
  cancelled: { label: '已取消', color: 'gray' },
};

export const TOOL_STATUS_META: Record<string, BadgeMeta> = {
  running: { label: '执行中', color: 'arcoblue' },
  succeeded: { label: '成功', color: 'green' },
  failed: { label: '失败', color: 'red' },
  blocked_by_reviewer: { label: '已拦截', color: 'orange' },
};

export const REVIEW_DECISION_META: Record<string, BadgeMeta> = {
  skipped: { label: '免审放行', color: 'gray' },
  allow: { label: '审核通过', color: 'green' },
  deny: { label: '审核拒绝', color: 'red' },
};

export const AUDIT_SEVERITY_META: Record<string, BadgeMeta> = {
  info: { label: '常规', color: 'arcoblue' },
  warn: { label: '提醒', color: 'gold' },
  high: { label: '高危', color: 'orange' },
  critical: { label: '严重', color: 'red' },
};

export const AUDIT_OUTCOME_META: Record<string, BadgeMeta> = {
  success: { label: '成功', color: 'green' },
  denied: { label: '已拒绝', color: 'orange' },
  failure: { label: '失败', color: 'red' },
};

export const ACTOR_TYPE_LABEL: Record<string, string> = {
  admin: '管理员',
  user: '用户',
  agent: '助手',
  sandbox: '沙箱',
  system: '系统',
};

export const AUDIT_ACTION_LABEL: Record<string, string> = {
  'admin.user.updated': '变更用户权限或状态',
  'admin.run_trace.viewed': '查阅对话运行追踪',
  'admin.settings.updated': '修改系统参数配置',
  'admin.risk_policy.dispatched': '发布风控策略',
  'admin.provider.created': '新增上游服务商',
  'admin.provider.updated': '修改上游服务商配置',
  'admin.provider.deleted': '删除上游服务商',
  'admin.model.created': '新增模型配置',
  'admin.model.updated': '修改模型配置',
  'code.exec': '执行 JavaScript 代码',
  'admin.model.deleted': '删除模型配置',
  'admin.webhook.updated': '调整 Webhook 启用状态',
  'admin.webhook.deleted': '删除 Webhook',
  'admin.credit.adjusted': '调整用户账户余额',
  'admin.price_book.published': '发布计费价格表',
};

export const AUDIT_ACTION_OPTIONS = Object.entries(AUDIT_ACTION_LABEL).map(([value, label]) => ({
  value,
  label,
}));

export const RESOURCE_TYPE_LABEL: Record<string, string> = {
  user: '用户账号',
  agent_run: '对话运行',
  system_settings: '系统参数',
  risk_policy: '风控策略',
  code_exec: 'JavaScript 执行',
  assistant_template: '助手模板',
  sandbox: '沙箱实例',
  provider: '上游服务商',
  provider_model: '模型配置',
  assistant_webhook: '入站 Webhook',
  credit_account: '额度账户',
  credit_price_book: '计费价格表',
};

export const PROVIDER_DRIVER_LABEL: Record<string, string> = {
  openai_responses: 'OpenAI 兼容接口',
  tavily: 'Tavily 联网搜索',
};

export const MODEL_TYPE_META: Record<string, { label: string; color: string }> = {
  chat: { label: '对话模型', color: 'arcoblue' },
  embedding: { label: '向量模型', color: 'purple' },
};

export const MODEL_TYPE_OPTIONS = [
  { value: 'chat', label: '对话模型' },
  { value: 'embedding', label: '向量模型' },
];

export const CREDIT_ACCOUNT_STATUS_META: Record<string, BadgeMeta> = {
  active: { label: '正常', color: 'green' },
  frozen: { label: '已冻结', color: 'red' },
  overdraft: { label: '透支冻结', color: 'red' },
};

export const CREDIT_LEDGER_KIND_META: Record<string, BadgeMeta> = {
  grant: { label: '额度发放', color: 'green' },
  usage: { label: '用量扣减', color: 'arcoblue' },
  adjustment: { label: '人工调整', color: 'orange' },
  reversal: { label: '流水冲正', color: 'purple' },
};

export const DESKTOP_STATUS_META: Record<string, BadgeMeta> = {
  running: { label: '运行中', color: 'green' },
  paused: { label: '已暂停', color: 'orange' },
  creating: { label: '创建中', color: 'arcoblue' },
  initializing: { label: '初始化中', color: 'arcoblue' },
  resuming: { label: '恢复中', color: 'arcoblue' },
  pausing: { label: '暂停中', color: 'orange' },
  destroying: { label: '销毁中', color: 'red' },
  destroyed: { label: '已销毁', color: 'gray' },
  failed: { label: '运行异常', color: 'red' },
  cold: { label: '未创建', color: 'gray' },
};

export function formatDesktopStatus(status?: string): BadgeMeta {
  if (!status) return { label: '未知状态', color: 'gray' };
  return DESKTOP_STATUS_META[status] ?? { label: '其他状态', color: 'gray' };
}

export const WEBHOOK_DELIVERY_STATUS_META: Record<string, BadgeMeta> = {
  accepted: { label: '已接收', color: 'green' },
  rejected: { label: '已拒绝', color: 'orange' },
  error: { label: '投递失败', color: 'red' },
};

export function formatWebhookDeliveryStatus(status?: string): BadgeMeta {
  if (!status) return { label: '未触发', color: 'gray' };
  return WEBHOOK_DELIVERY_STATUS_META[status] ?? { label: '未知状态', color: 'gray' };
}

export function formatWebhookState(enabled: boolean, disabledByAdmin: boolean): BadgeMeta {
  if (disabledByAdmin) return { label: '管理员停用', color: 'red' };
  if (!enabled) return { label: '用户已停用', color: 'gray' };
  return { label: '生效中', color: 'green' };
}

export function formatCreditAccountStatus(status?: string, frozenReason?: string): BadgeMeta {
  if (status === 'frozen') {
    return frozenReason === 'overdraft'
      ? CREDIT_ACCOUNT_STATUS_META.overdraft
      : CREDIT_ACCOUNT_STATUS_META.frozen;
  }
  return CREDIT_ACCOUNT_STATUS_META.active;
}

export function formatCreditLedgerKind(kind?: string): BadgeMeta {
  if (!kind) return { label: '其他变动', color: 'gray' };
  return CREDIT_LEDGER_KIND_META[kind] ?? { label: '其他变动', color: 'gray' };
}

export const REMINDER_TRIGGER_LABEL: Record<string, string> = {
  time: '当前时间同步',
  new_user_msg: '新用户消息',
  new_user_message: '新用户消息',
  core_memory_delta: '核心记忆更新',
  schedule: '定时任务触发',
  due_schedule: '定时任务触发',
  webhook: 'Webhook 入站事件',
  proactive_chat: '主动问候触发',
  proactive_news: '热点资讯分享',
  step_warning: '步数接近上限提醒',
  step_limit_warning: '步数接近上限提醒',
  context_compacted: '上下文自动压缩',
};

export const BUILTIN_TOOL_LABELS: Record<string, string> = {
  send_message: '发送回复消息',
  timeline_read: '回看历史对话',
  fetch_hot_news: '获取热门资讯',
  core_memory_create_section: '创建核心记忆分组',
  core_memory_add_entry: '新增核心记忆',
  core_memory_update_entry: '更新核心记忆',
  core_memory_delete_entry: '删除核心记忆',
  core_memory_read_all: '读取核心记忆',
  episodic_memory_search: '检索长期记忆',
  episodic_memory_record: '记录长期记忆',
  episodic_memory_invalidate: '作废长期记忆',
  memory_summary_search: '检索历史阶段摘要',
  memory_detail_search: '检索历史阶段明细',
  media_inspect: '查看图片或文档',
  web_search: '联网搜索',
  web_extract: '抓取网页内容',
  schedule_create: '创建定时任务',
  schedule_list: '查看定时任务',
  schedule_delete: '删除定时任务',
  sandbox_shell_open: '启动沙箱终端',
  sandbox_shell_exec: '执行终端命令',
  sandbox_shell_poll: '读取终端输出',
  sandbox_shell_interact: '终端交互输入',
  sandbox_file_read: '读取沙箱文件',
  sandbox_file_list: '浏览沙箱目录',
  sandbox_file_write: '写入沙箱文件',
  sandbox_file_edit: '编辑沙箱文件',
  sandbox_file_import: '导入文件到沙箱',
  sandbox_file_export: '导出沙箱文件',
  sandbox_browser: '浏览器操作',
  run_code: '执行 JavaScript',
};

export const TOOL_SELECT_OPTIONS = Object.entries(BUILTIN_TOOL_LABELS).map(([value, label]) => ({
  value,
  label,
}));

export function formatToolName(rawName: string): string {
  if (!rawName) return '未知工具';
  if (BUILTIN_TOOL_LABELS[rawName]) {
    return BUILTIN_TOOL_LABELS[rawName];
  }
  if (rawName.startsWith('mcp_')) {
    const parts = rawName.slice(4).split('_').filter(Boolean);
    const toolLabel = parts.length > 1 ? parts.slice(1).join(' ') : parts[0] ?? '扩展操作';
    return `外部工具 · ${toolLabel}`;
  }
  if (rawName.endsWith('*')) {
    const prefix = rawName.slice(0, -1);
    if (prefix === 'sandbox_shell_') return '全部沙箱终端工具';
    if (prefix === 'sandbox_file_') return '全部沙箱文件工具';
    if (prefix === 'sandbox_') return '全部沙箱工具';
    if (prefix === 'mcp_') return '全部外部扩展工具';
    return `匹配规则（${rawName}）`;
  }
  return rawName;
}

export function formatAuditAction(action: string): string {
  return AUDIT_ACTION_LABEL[action] ?? '其他管理操作';
}

export function formatResourceType(resourceType?: string): string {
  if (!resourceType) return '—';
  return RESOURCE_TYPE_LABEL[resourceType] ?? '平台资源';
}

export function formatDateTime(value?: string | null): string {
  if (!value) return '—';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return '—';
  return new Intl.DateTimeFormat('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  }).format(d);
}

export function formatPercent(ratio?: number | null): string {
  if (ratio == null || Number.isNaN(ratio)) return '0.0%';
  return `${(ratio * 100).toFixed(1)}%`;
}

export function formatDurationMs(ms?: number | null): string {
  if (ms == null || ms < 0) return '—';
  if (ms < 1000) return `${ms} 毫秒`;
  return `${(ms / 1000).toFixed(2)} 秒`;
}

export function formatNumber(n?: number | null): string {
  if (n == null || Number.isNaN(n)) return '0';
  return new Intl.NumberFormat('zh-CN').format(n);
}

export const USD_MICROS_PER_DOLLAR = 1_000_000;

/**
 * Formats integer USD micros (1 USD = 1,000,000 micros) as a clean USD currency string
 * with at least 2 decimal places and up to 6 significant fractional digits (no float drift).
 */
export function formatUsdMicros(
  micros?: number | null,
  options?: { signed?: boolean; minDecimals?: number },
): string {
  const n = typeof micros === 'number' && Number.isFinite(micros) ? Math.trunc(micros) : 0;
  const minDecimals = options?.minDecimals ?? 2;
  const neg = n < 0;
  const abs = Math.abs(n);
  const whole = Math.floor(abs / USD_MICROS_PER_DOLLAR);
  const fracRaw = String(abs % USD_MICROS_PER_DOLLAR).padStart(6, '0');
  let frac = fracRaw.replace(/0+$/, '');
  if (frac.length < minDecimals) {
    frac = frac.padEnd(minDecimals, '0');
  }
  const wholeStr = whole.toLocaleString('en-US');
  const sign = neg ? '-' : options?.signed && n > 0 ? '+' : '';
  return frac.length > 0 ? `${sign}$${wholeStr}.${frac}` : `${sign}$${wholeStr}`;
}

/**
 * Converts a decimal USD value (up to 6 decimal places) into exact integer USD micros.
 */
export function usdToMicros(input: number | string | null | undefined): number | null {
  if (input === null || input === undefined) return null;
  const raw =
    typeof input === 'number'
      ? input.toFixed(6).replace(/\.?0+$/, '')
      : String(input).trim();
  if (!raw) return null;
  const match = /^([+-]?)(\d*)(?:\.(\d*))?$/.exec(raw);
  if (!match) return null;
  const [, signStr, wholePart, fracPart = ''] = match;
  if (!wholePart && !fracPart) return null;
  if (fracPart.length > 6) return null;
  const whole = Number(wholePart || '0');
  const frac = Number(fracPart.padEnd(6, '0'));
  const total = whole * USD_MICROS_PER_DOLLAR + frac;
  if (!Number.isSafeInteger(total)) return null;
  return signStr === '-' ? -total : total;
}

export function microsToUsdNumber(micros?: number | null): number {
  if (typeof micros !== 'number' || !Number.isFinite(micros)) return 0;
  return Number((Math.trunc(micros) / USD_MICROS_PER_DOLLAR).toFixed(6));
}

export function formatAuditSummary(action: string, metadata?: Record<string, unknown>): string {
  if (!metadata || Object.keys(metadata).length === 0) {
    return formatAuditAction(action);
  }
  if (action === 'admin.user.updated') {
    const changes: string[] = [];
    if (typeof metadata.role === 'string' && ROLE_META[metadata.role]) {
      changes.push(`角色调整为「${ROLE_META[metadata.role].label}」`);
    }
    if (typeof metadata.status === 'string' && USER_STATUS_META[metadata.status]) {
      changes.push(`状态调整为「${USER_STATUS_META[metadata.status].label}」`);
    }
    return changes.length > 0 ? changes.join('，') : '变更用户权限或状态';
  }
  if (action === 'admin.settings.updated') {
    const keys = Array.isArray(metadata.updated_keys) ? metadata.updated_keys.length : 0;
    return keys > 0 ? `更新 ${keys} 项系统参数` : '修改系统参数配置';
  }
  if (action === 'admin.risk_policy.dispatched') {
    const note = typeof metadata.note === 'string' && metadata.note ? `：${metadata.note}` : '';
    return `发布新风控策略${note}`;
  }
  if (action === 'admin.provider.created' || action === 'admin.provider.updated') {
    const name = typeof metadata.name === 'string' && metadata.name ? `「${metadata.name}」` : '';
    const verb = action === 'admin.provider.created' ? '新增' : '更新';
    return `${verb}服务商${name}`;
  }
  if (action === 'admin.model.created' || action === 'admin.model.updated') {
    const name =
      (typeof metadata.display_name === 'string' && metadata.display_name) ||
      (typeof metadata.model_id === 'string' && metadata.model_id) ||
      '';
    const verb = action === 'admin.model.created' ? '新增' : '更新';
    return name ? `${verb}模型「${name}」` : formatAuditAction(action);
  }
  return formatAuditAction(action);
}
