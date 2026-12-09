import { NextResponse } from 'next/server';
import { translateApiError } from '@/lib/api/error-map';
import {
  buildBackendUrl,
  clearAuthCookies,
  fetchCurrentUser,
  readSessionCookies,
  setAuthCookies,
} from '@/lib/server/backend';
import type { AuthTokens, User } from '@/lib/types/admin';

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
    // Another tab may have renewed the cookies while this tab waited for the session lock.
    if (accessToken) {
      const current = await fetchCurrentUser(accessToken);
      if (current.ok) {
        const user = (await current.json()) as User;
        return user.role === 'admin'
          ? new NextResponse(null, { status: 204 })
          : sessionError(403, true);
      }
      if (current.status !== 401) return sessionError(current.status);
    }

    if (!refreshToken) return sessionError(401, true);

    const upstream = await fetch(buildBackendUrl('/auth/refresh'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ refresh_token: refreshToken }),
      cache: 'no-store',
    });
    if (!upstream.ok) {
      return sessionError(upstream.status, upstream.status === 401 || upstream.status === 403);
    }

    const tokens = (await upstream.json()) as AuthTokens;
    if (!tokens.access_token || !tokens.refresh_token || !tokens.user) return sessionError(502);
    if (tokens.user.role !== 'admin') return sessionError(403, true);

    const response = new NextResponse(null, { status: 204 });
    setAuthCookies(response, tokens);
    return response;
  } catch {
    return sessionError(502);
  }
}
