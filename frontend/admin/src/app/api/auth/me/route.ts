import { NextResponse } from 'next/server';
import { translateApiError } from '@/lib/api/error-map';
import { fetchCurrentUser, readSessionCookies } from '@/lib/server/backend';
import type { User } from '@/lib/types/admin';

export async function GET() {
  const { accessToken } = await readSessionCookies();
  if (!accessToken) {
    return NextResponse.json({ message: '未登录' }, { status: 401 });
  }

  try {
    const upstream = await fetchCurrentUser(accessToken);
    if (!upstream.ok) {
      return NextResponse.json(
        { message: translateApiError(upstream.status) },
        { status: upstream.status },
      );
    }

    const user = (await upstream.json()) as User;
    if (user.role !== 'admin') {
      return NextResponse.json({ message: '当前账号无管理后台访问权限' }, { status: 403 });
    }

    return NextResponse.json({ user });
  } catch {
    return NextResponse.json({ message: translateApiError(502) }, { status: 502 });
  }
}
