import { NextResponse } from 'next/server';
import {
  buildBackendUrl,
  clearAuthCookies,
  readSessionCookies,
  refreshSessionTokens,
  setAuthCookies,
} from '@/lib/server/backend';
import type { AuthTokens, User } from '@/lib/types/admin';

async function fetchCurrentUser(accessToken: string): Promise<Response> {
  return fetch(buildBackendUrl('/me'), {
    method: 'GET',
    headers: { Authorization: `Bearer ${accessToken}` },
    cache: 'no-store',
  });
}

export async function GET() {
  const { accessToken, refreshToken } = await readSessionCookies();
  if (!accessToken && !refreshToken) {
    return NextResponse.json({ message: '未登录' }, { status: 401 });
  }

  let rotatedTokens: AuthTokens | null = null;
  let tokenToUse = accessToken;

  try {
    if (!tokenToUse && refreshToken) {
      rotatedTokens = await refreshSessionTokens(refreshToken);
      if (!rotatedTokens) {
        const res = NextResponse.json({ message: '登录已过期，请重新登录' }, { status: 401 });
        clearAuthCookies(res);
        return res;
      }
      tokenToUse = rotatedTokens.access_token;
    }

    let upstream = await fetchCurrentUser(tokenToUse!);
    if (upstream.status === 401 && refreshToken && !rotatedTokens) {
      rotatedTokens = await refreshSessionTokens(refreshToken);
      if (rotatedTokens) {
        upstream = await fetchCurrentUser(rotatedTokens.access_token);
      }
    }

    if (!upstream.ok) {
      const res = NextResponse.json({ message: '登录已过期，请重新登录' }, { status: 401 });
      clearAuthCookies(res);
      return res;
    }

    const user = (await upstream.json()) as User;
    if (user.role !== 'admin') {
      const res = NextResponse.json({ message: '当前账号无管理后台访问权限' }, { status: 403 });
      clearAuthCookies(res);
      return res;
    }

    const res = NextResponse.json({ user }, { status: 200 });
    if (rotatedTokens) {
      setAuthCookies(res, rotatedTokens);
    }
    return res;
  } catch {
    return NextResponse.json({ message: '无法连接认证服务，请确认后端服务已启动' }, { status: 502 });
  }
}
