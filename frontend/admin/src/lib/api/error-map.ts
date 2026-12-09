export interface BackendErrorPayload {
  code?: string;
  error?: string;
}

const CODE_MESSAGES: Record<string, string> = {
  invalid_input: '提交的参数格式有误，请检查后重试',
  unauthorized: '登录已过期或账号密码错误，请重新登录',
  forbidden: '当前账号无权限执行此操作',
  not_found: '目标记录不存在或已被删除',
  conflict: '数据存在冲突，请刷新后重试',
  internal_error: '服务暂时不可用，请稍后重试',
  insufficient_credits: '可用额度不足，无法完成操作',
  credit_account_frozen: '该用户额度账户已冻结，请先恢复或补充额度',
  invalid_credit_delta: '额度调整数量无效，请输入非零整数',
  credit_price_missing: '尚未配置对应的计费定价项，请检查计费配置',
};

export function translateApiError(status: number, payload?: BackendErrorPayload | null): string {
  const raw = (payload?.error ?? '').toLowerCase();

  if (raw.includes('suspended')) {
    return '该账号已被停用，无法登录';
  }
  if (raw.includes('max_calls_per_run')) {
    return '单轮调用上限不能小于 0';
  }
  if (raw.includes('blocked_arg_patterns') && raw.includes('regex')) {
    return '高危参数拦截规则存在无效的正则表达式，请检查语法';
  }
  if (raw.includes('blocked_arg_patterns') && raw.includes('empty')) {
    return '高危参数拦截规则不能为空';
  }
  if (raw.includes('alert_threshold')) {
    return '异常告警阈值不能小于 0';
  }
  if (raw.includes('reasoning_effort')) {
    return '思考深度不在允许的 6 档范围内';
  }
  if (raw.includes('max_input_tokens')) {
    return '单次最大输入长度超出平台限制（最高 1,000,000）';
  }
  if (raw.includes('max_output_tokens')) {
    return '单次最大输出长度超出平台限制（最高 128,000）';
  }
  if (raw.includes('compact_ratio')) {
    return '自动压缩触发比例须在 1% 至 95% 之间';
  }
  if (raw.includes('base_url')) {
    return '接口地址格式无效，须以 http:// 或 https:// 开头';
  }
  if (raw.includes('embedding_dimensions')) {
    return '向量维度须在 1 至 4096 之间';
  }
  if (raw.includes('provider name')) {
    return '服务商名称不能为空';
  }
  if (raw.includes('model_id')) {
    return '模型标识不能为空';
  }
  if (raw.includes('llm providers')) {
    return '仅大模型服务商支持挂载模型';
  }
  if (raw.includes('max_uses')) {
    return '最大使用次数必须为正整数';
  }
  if (payload?.code && CODE_MESSAGES[payload.code]) {
    return CODE_MESSAGES[payload.code];
  }
  if (raw.includes('not configured')) {
    return '当前服务模块尚未启用，请联系平台运维检查部署配置';
  }
  if (raw.includes('duplicate') || raw.includes('already exists') || raw.includes('unique')) {
    return '已存在相同记录，请更换名称或编号后重试';
  }

  if (status === 401) return CODE_MESSAGES.unauthorized;
  if (status === 403) return CODE_MESSAGES.forbidden;
  if (status === 404) return CODE_MESSAGES.not_found;
  if (status === 409) return CODE_MESSAGES.conflict;
  if (status >= 500) return CODE_MESSAGES.internal_error;

  return '操作未能完成，请稍后重试';
}
