export interface BackendErrorBody {
  code?: string;
  error?: string;
}

export function translateClientError(status: number, body?: BackendErrorBody | null): string {
  const raw = (body?.error ?? '').toLowerCase();

  if (body?.code === 'invite_invalid' || raw.includes('invite')) {
    return '邀请码无效、已过期或已用完';
  }
  if (raw.includes('suspended')) {
    return '账号当前无法登录，请联系管理员';
  }
  if (raw.includes('password must be at least')) {
    return '密码长度至少需要 6 位';
  }
  if (raw.includes('valid email')) {
    return '请输入有效的邮箱地址';
  }
  if (raw.includes('username must be')) {
    return '用户名长度需在 2 至 64 个字符之间';
  }
  if (raw.includes('duplicate') || raw.includes('already exists') || raw.includes('unique')) {
    return '邮箱或用户名已被使用';
  }
  if (raw.includes('future run_at')) {
    return '单次提醒时间必须晚于当前时间';
  }
  if (raw.includes('name and endpoint')) {
    return '请填写名称和服务地址';
  }

  if (status === 401) return '账号或密码有误，或登录已过期';
  if (status === 403) return '当前账号暂无权限执行此操作';
  if (status === 404) return '内容不存在或已被移除';
  if (status === 409) return '信息已更新，请刷新后重试';
  if (status >= 500) return '服务暂时忙碌，请稍后再试';

  return '网络开小差了，请稍后重试';
}
