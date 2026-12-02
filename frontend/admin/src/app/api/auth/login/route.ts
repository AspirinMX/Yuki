import { NextResponse } from 'next/server';
import { buildBackendUrl, setAuthCookies } from '@/lib/server/backend';
import { translateApiError, type BackendErrorPayload } from '@/lib/api/error-map';
import type { AuthTokens } from '@/lib/types/admin';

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
    upstream = await fetch(buildBackendUrl('/auth/login'), {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'User-Agent': request.headers.get('user-agent') ?? 'yuki-admin-web',
      },
      body: JSON.stringify({
        identifier,
        password,
        platform: 'admin_web',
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

  const tokens = (await upstream.json()) as AuthTokens;
  if (tokens.user?.role !== 'admin') {
    // 立即吊销非管理员登录产生的临时会话，不写入后台 Cookie
    if (tokens.access_token) {
      await fetch(buildBackendUrl('/auth/logout'), {
        method: 'POST',
        headers: { Authorization: `Bearer ${tokens.access_token}` },
        cache: 'no-store',
      }).catch(() => undefined);
    }
    return NextResponse.json(
      { message: '当前账号无管理后台访问权限，请使用管理员账号登录' },
      { status: 403 },
    );
  }

  const res = NextResponse.json({ user: tokens.user }, { status: 200 });
  setAuthCookies(res, tokens);
  return res;
}
