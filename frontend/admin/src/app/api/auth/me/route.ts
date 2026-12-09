import { NextResponse } from 'next/server';
import { translateApiError } from '@/lib/api/error-map';
import { clearAuthCookies, fetchCurrentAdmin, readSessionCookies } from '@/lib/server/backend';
import type { AdminAccount } from '@/lib/types/admin';

export async function GET() {
  const { accessToken } = await readSessionCookies();
  if (!accessToken) {
    return NextResponse.json({ message: '未登录' }, { status: 401 });
  }

  try {
    const upstream = await fetchCurrentAdmin(accessToken);
    if (!upstream.ok) {
      const res = NextResponse.json(
        { message: translateApiError(upstream.status) },
        { status: upstream.status },
      );
      if (upstream.status === 401 || upstream.status === 403) {
        clearAuthCookies(res);
      }
      return res;
    }

    const admin = (await upstream.json()) as AdminAccount;
    return NextResponse.json({ user: admin });
  } catch {
    return NextResponse.json({ message: translateApiError(502) }, { status: 502 });
  }
}
