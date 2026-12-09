import { NextResponse, type NextRequest } from 'next/server';

const ACCESS_COOKIE = 'yuki_admin_access';
const REFRESH_COOKIE = 'yuki_admin_refresh';

export function proxy(request: NextRequest) {
  const { pathname } = request.nextUrl;

  if (
    pathname.startsWith('/api') ||
    pathname.startsWith('/_next') ||
    pathname === '/favicon.ico' ||
    pathname.includes('.')
  ) {
    return NextResponse.next();
  }

  const hasSessionCookie =
    request.cookies.has(ACCESS_COOKIE) || request.cookies.has(REFRESH_COOKIE);

  if (pathname === '/login') {
    return NextResponse.next();
  }

  if (!hasSessionCookie) {
    const loginUrl = new URL('/login', request.url);
    const fullTarget = `${pathname}${request.nextUrl.search}`;
    if (fullTarget !== '/') {
      loginUrl.searchParams.set('next', fullTarget);
    }
    return NextResponse.redirect(loginUrl);
  }

  return NextResponse.next();
}

export const config = {
  matcher: ['/((?!_next/static|_next/image|favicon.ico).*)'],
};
