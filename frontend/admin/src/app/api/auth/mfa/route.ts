import { NextResponse } from 'next/server';
import { buildBackendUrl, setAuthCookies } from '@/lib/server/backend';
import { translateApiError, type BackendErrorPayload } from '@/lib/api/error-map';
import type { AdminAuthTokens } from '@/lib/types/admin';

export async function POST(request: Request) {
  let body: { mfa_token?: string; code?: string };
  try {
    body = (await request.json()) as { mfa_token?: string; code?: string };
  } catch {
    return NextResponse.json({ message: '请输入验证码' }, { status: 400 });
  }

  const mfaToken = (body.mfa_token ?? '').trim();
  const code = (body.code ?? '').trim();
  if (!mfaToken || !code) {
    return NextResponse.json({ message: '请输入动态验证码或恢复码' }, { status: 400 });
  }

  let upstream: Response;
  try {
    upstream = await fetch(buildBackendUrl('/admin/auth/mfa/verify'), {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'User-Agent': request.headers.get('user-agent') ?? 'yuki-admin-web',
      },
      body: JSON.stringify({
        mfa_token: mfaToken,
        code,
        device_name: 'Yuki Admin Console',
      }),
      cache: 'no-store',
    });
  } catch {
    return NextResponse.json({ message: '无法连接认证服务' }, { status: 502 });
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
  if (!tokens.access_token || !tokens.refresh_token || !tokens.expires_at || !tokens.admin) {
    return NextResponse.json({ message: '验证响应异常' }, { status: 502 });
  }

  const res = NextResponse.json({ user: tokens.admin }, { status: 200 });
  setAuthCookies(res, {
    access_token: tokens.access_token,
    refresh_token: tokens.refresh_token,
    expires_at: tokens.expires_at,
  });
  return res;
}
