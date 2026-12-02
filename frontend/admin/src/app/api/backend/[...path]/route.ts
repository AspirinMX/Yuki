import { NextResponse, type NextRequest } from 'next/server';
import {
  buildBackendUrl,
  clearAuthCookies,
  readSessionCookies,
  refreshSessionTokens,
  setAuthCookies,
} from '@/lib/server/backend';
import { translateApiError, type BackendErrorPayload } from '@/lib/api/error-map';
import type { AuthTokens } from '@/lib/types/admin';

function isAllowedProxyPath(segments: string[]): boolean {
  if (segments.length === 0) return false;
  if (segments[0] === 'admin') return true;
  if (
    segments.length === 1 &&
    (segments[0] === 'me' || segments[0] === 'tools' || segments[0] === 'models')
  ) {
    return true;
  }
  return false;
}

async function handleProxy(
  request: NextRequest,
  context: { params: Promise<{ path: string[] }> },
) {
  const { path } = await context.params;
  if (!isAllowedProxyPath(path)) {
    return NextResponse.json({ message: '目标接口不存在' }, { status: 404 });
  }

  const { accessToken, refreshToken } = await readSessionCookies();
  if (!accessToken && !refreshToken) {
    return NextResponse.json({ message: '登录已过期，请重新登录' }, { status: 401 });
  }

  const targetUrl = buildBackendUrl(`/${path.join('/')}`, request.nextUrl.search);
  const method = request.method;
  const hasBody = method !== 'GET' && method !== 'HEAD' && method !== 'DELETE';
  const rawBody = hasBody ? await request.text() : undefined;

  const forward = async (token: string) => {
    const headers: Record<string, string> = {
      Authorization: `Bearer ${token}`,
    };
    if (hasBody && rawBody) {
      headers['Content-Type'] = request.headers.get('content-type') ?? 'application/json';
    }
    const reqId = request.headers.get('x-request-id');
    if (reqId) headers['X-Request-Id'] = reqId;
    return fetch(targetUrl, {
      method,
      headers,
      body: hasBody ? rawBody : undefined,
      cache: 'no-store',
    });
  };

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

    let upstream = await forward(tokenToUse!);
    if (upstream.status === 401 && refreshToken && !rotatedTokens) {
      rotatedTokens = await refreshSessionTokens(refreshToken);
      if (rotatedTokens) {
        upstream = await forward(rotatedTokens.access_token);
      }
    }

    if (upstream.status === 204) {
      const res = new NextResponse(null, { status: 204 });
      if (rotatedTokens) setAuthCookies(res, rotatedTokens);
      return res;
    }

    const contentType = upstream.headers.get('content-type') ?? '';
    const isJson = contentType.includes('application/json');
    const data = isJson ? await upstream.json().catch(() => null) : await upstream.text();

    if (!upstream.ok) {
      const message = translateApiError(
        upstream.status,
        isJson ? (data as BackendErrorPayload | null) : null,
      );
      const res = NextResponse.json({ message }, { status: upstream.status });
      if (upstream.status === 401) {
        clearAuthCookies(res);
      } else if (rotatedTokens) {
        setAuthCookies(res, rotatedTokens);
      }
      return res;
    }

    const res = isJson
      ? NextResponse.json(data, { status: upstream.status })
      : new NextResponse(String(data ?? ''), { status: upstream.status });
    if (rotatedTokens) {
      setAuthCookies(res, rotatedTokens);
    }
    return res;
  } catch {
    return NextResponse.json({ message: '无法连接后端服务，请稍后重试' }, { status: 502 });
  }
}

export const GET = handleProxy;
export const POST = handleProxy;
export const PATCH = handleProxy;
export const PUT = handleProxy;
export const DELETE = handleProxy;
