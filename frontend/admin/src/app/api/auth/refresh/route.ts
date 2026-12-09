import { NextResponse } from 'next/server';
import { translateApiError } from '@/lib/api/error-map';
import {
  buildBackendUrl,
  clearAuthCookies,
  fetchCurrentAdmin,
  readSessionCookies,
  setAuthCookies,
} from '@/lib/server/backend';
import type { AdminAuthTokens } from '@/lib/types/admin';

function sessionError(status: number, clearCookies = false) {
  const res = NextResponse.json({ message: translateApiError(status) }, { status });
  if (clearCookies) {
    clearAuthCookies(res);
  }
  return res;
}

export async function POST() {
  const { accessToken, refreshToken } = await readSessionCookies();

  try {
    if (accessToken) {
      const current = await fetchCurrentAdmin(accessToken);
      if (current.ok) {
        return new NextResponse(null, { status: 204 });
      }
      if (current.status !== 401) {
        return sessionError(current.status, current.status === 403);
      }
    }

    if (!refreshToken) return sessionError(401, true);

    const upstream = await fetch(buildBackendUrl('/admin/auth/refresh'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ refresh_token: refreshToken }),
      cache: 'no-store',
    });
    if (!upstream.ok) {
      return sessionError(upstream.status, upstream.status === 401 || upstream.status === 403);
    }

    const tokens = (await upstream.json()) as AdminAuthTokens;
    if (!tokens.access_token || !tokens.refresh_token || !tokens.expires_at || !tokens.admin) {
      return sessionError(502);
    }

    const response = new NextResponse(null, { status: 204 });
    setAuthCookies(response, {
      access_token: tokens.access_token,
      refresh_token: tokens.refresh_token,
      expires_at: tokens.expires_at,
    });
    return response;
  } catch {
    return sessionError(502);
  }
}
