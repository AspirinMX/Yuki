import { cookies } from 'next/headers';
import type { NextResponse } from 'next/server';
import type { AuthTokens } from '@/lib/types/admin';

export const ACCESS_COOKIE = 'yuki_admin_access';
export const REFRESH_COOKIE = 'yuki_admin_refresh';

const DEFAULT_BACKEND_URL = 'http://localhost:8080';

export function getBackendBaseUrl(): string {
  const raw = process.env.BACKEND_API_URL || DEFAULT_BACKEND_URL;
  return raw.replace(/\/+$/, '');
}

export function buildBackendUrl(apiPath: string, search?: string): string {
  const normalized = apiPath.startsWith('/') ? apiPath : `/${apiPath}`;
  const query = search ? (search.startsWith('?') ? search : `?${search}`) : '';
  return `${getBackendBaseUrl()}/api/v1${normalized}${query}`;
}

export function setAuthCookies(res: NextResponse, tokens: AuthTokens): void {
  const isProd = process.env.NODE_ENV === 'production';
  const accessExp = new Date(tokens.expires_at);
  const maxAgeAccess = Number.isNaN(accessExp.getTime())
    ? 60 * 15
    : Math.max(60, Math.floor((accessExp.getTime() - Date.now()) / 1000));

  res.cookies.set(ACCESS_COOKIE, tokens.access_token, {
    httpOnly: true,
    sameSite: 'lax',
    secure: isProd,
    path: '/',
    maxAge: maxAgeAccess,
  });

  res.cookies.set(REFRESH_COOKIE, tokens.refresh_token, {
    httpOnly: true,
    sameSite: 'lax',
    secure: isProd,
    path: '/',
    maxAge: 60 * 60 * 24 * 30,
  });
}

export function clearAuthCookies(res: NextResponse): void {
  res.cookies.delete(ACCESS_COOKIE);
  res.cookies.delete(REFRESH_COOKIE);
}

export async function readSessionCookies(): Promise<{
  accessToken?: string;
  refreshToken?: string;
}> {
  const store = await cookies();
  return {
    accessToken: store.get(ACCESS_COOKIE)?.value,
    refreshToken: store.get(REFRESH_COOKIE)?.value,
  };
}

export async function refreshSessionTokens(refreshToken: string): Promise<AuthTokens | null> {
  try {
    const upstream = await fetch(buildBackendUrl('/auth/refresh'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ refresh_token: refreshToken }),
      cache: 'no-store',
    });
    if (!upstream.ok) {
      return null;
    }
    const tokens = (await upstream.json()) as AuthTokens;
    if (!tokens.access_token || tokens.user?.role !== 'admin') {
      return null;
    }
    return tokens;
  } catch {
    return null;
  }
}
