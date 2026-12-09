import { NextResponse } from 'next/server';
import { buildBackendUrl, clearAuthCookies, readSessionCookies } from '@/lib/server/backend';

export async function POST() {
  const { accessToken } = await readSessionCookies();
  if (accessToken) {
    await fetch(buildBackendUrl('/admin/auth/logout'), {
      method: 'POST',
      headers: { Authorization: `Bearer ${accessToken}` },
      cache: 'no-store',
    }).catch(() => undefined);
  }
  const res = NextResponse.json({ ok: true }, { status: 200 });
  clearAuthCookies(res);
  return res;
}
