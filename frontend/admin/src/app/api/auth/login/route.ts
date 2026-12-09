import { NextResponse } from 'next/server';
import { buildBackendUrl, setAuthCookies } from '@/lib/server/backend';
import { translateApiError, type BackendErrorPayload } from '@/lib/api/error-map';
import type { AdminAuthTokens } from '@/lib/types/admin';

interface LoginBody {
  identifier?: string;
  password?: string;
}

export async function POST(request: Request) {
  let body: LoginBody;
  try {
    body = (await request.json()) as LoginBody;
  } catch {
    return NextResponse.json({ message: '请输入账号和密码' }, { status: 400 });
  }

  const identifier = (body.identifier ?? '').trim();
  const password = body.password ?? '';
  if (!identifier || !password) {
    return NextResponse.json({ message: '请输入账号和密码' }, { status: 400 });
  }

  let upstream: Response;
  try {
    upstream = await fetch(buildBackendUrl('/admin/auth/login'), {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'User-Agent': request.headers.get('user-agent') ?? 'yuki-admin-web',
      },
      body: JSON.stringify({
        identifier,
        password,
        device_name: 'Yuki Admin Console',
      }),
      cache: 'no-store',
    });
  } catch {
    return NextResponse.json({ message: '无法连接认证服务，请确认后端服务已启动' }, { status: 502 });
  }

  if (!upstream.ok) {
    let payload: BackendErrorPayload | null = null;
    try {
      payload = (await upstream.json()) as BackendErrorPayload;
    } catch {
      payload = null;
    }
    return NextResponse.json(
      { message: translateApiError(upstream.status, payload) },
      { status: upstream.status },
    );
  }

  const tokens = (await upstream.json()) as AdminAuthTokens;
  if (tokens.mfa_required && tokens.mfa_token) {
    return NextResponse.json(
      { mfa_required: true, mfa_token: tokens.mfa_token, user: tokens.admin },
      { status: 200 },
    );
  }
  if (!tokens.access_token || !tokens.refresh_token || !tokens.expires_at || !tokens.admin) {
    return NextResponse.json({ message: '管理员登录响应异常' }, { status: 502 });
  }

  const res = NextResponse.json({ user: tokens.admin }, { status: 200 });
  setAuthCookies(res, {
    access_token: tokens.access_token,
    refresh_token: tokens.refresh_token,
    expires_at: tokens.expires_at,
  });
  return res;
}
