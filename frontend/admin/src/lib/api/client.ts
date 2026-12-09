export class ApiError extends Error {
  status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

type UnauthorizedHandler = () => void;
let unauthorizedHandler: UnauthorizedHandler | null = null;
let refreshInFlight: Promise<void> | null = null;
let refreshRevision = 0;
let sessionGeneration = 0;

export function registerUnauthorizedHandler(handler: UnauthorizedHandler | null): void {
  unauthorizedHandler = handler;
}

interface RequestOptions {
  method?: 'GET' | 'POST' | 'PATCH' | 'PUT' | 'DELETE';
  body?: unknown;
  query?: Record<string, string | number | boolean | undefined | null>;
  refreshOnUnauthorized?: boolean;
  redirectOnUnauthorized?: boolean;
}

async function withSessionLock<T>(action: () => Promise<T>): Promise<T> {
  if (typeof navigator !== 'undefined' && navigator.locks) {
    return navigator.locks.request('yuki-admin-session', action);
  }
  return action();
}

function refreshSession(): Promise<void> {
  refreshInFlight ??= withSessionLock(async () => {
    await requestJson<void>('/api/auth/refresh', {
      method: 'POST',
      refreshOnUnauthorized: false,
      redirectOnUnauthorized: false,
    });
    refreshRevision++;
  }).finally(() => {
    refreshInFlight = null;
  });
  return refreshInFlight;
}

export async function changeSession<T>(
  path: '/api/auth/login' | '/api/auth/mfa' | '/api/auth/logout',
  body?: unknown,
): Promise<T> {
  sessionGeneration++;
  await refreshInFlight?.catch(() => undefined);
  return withSessionLock(() => requestJson<T>(path, {
    method: 'POST',
    body,
    refreshOnUnauthorized: false,
    redirectOnUnauthorized: false,
  }));
}

function buildQueryString(
  query?: Record<string, string | number | boolean | undefined | null>,
): string {
  if (!query) return '';
  const params = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) {
    if (v === undefined || v === null || v === '') continue;
    params.set(k, String(v));
  }
  const str = params.toString();
  return str ? `?${str}` : '';
}

export async function requestJson<T>(url: string, options: RequestOptions = {}): Promise<T> {
  const { method = 'GET', body, query, refreshOnUnauthorized = true, redirectOnUnauthorized = true } = options;
  const fullUrl = `${url}${buildQueryString(query)}`;
  const requestBody = body !== undefined ? JSON.stringify(body) : undefined;
  const send = () => fetch(fullUrl, {
    method,
    headers: requestBody !== undefined ? { 'Content-Type': 'application/json' } : undefined,
    body: requestBody,
    cache: 'no-store',
  });
  const generation = sessionGeneration;
  const revision = refreshRevision;

  try {
    let res = await send();
    if (res.status === 401 && refreshOnUnauthorized) {
      // A request may return 401 after a concurrent request already renewed the cookies.
      if (generation === sessionGeneration && revision === refreshRevision) {
        await refreshSession();
      }
      if (generation !== sessionGeneration) {
        throw new ApiError(409, '登录状态已变化，请重试');
      }
      res = await send();
    }

    if (res.status === 204) return undefined as T;

    const data = (await res.json().catch(() => null)) as { message?: string } | T | null;
    if (!res.ok) {
      const error = data as { message?: string } | null;
      throw new ApiError(res.status, error?.message ?? '操作未能完成，请稍后重试');
    }

    return data as T;
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      if (refreshOnUnauthorized && generation !== sessionGeneration) {
        throw new ApiError(409, '登录状态已变化，请重试');
      }
      if (redirectOnUnauthorized) unauthorizedHandler?.();
    }
    throw error;
  }
}

export function adminRequest<T>(path: string, options?: RequestOptions): Promise<T> {
  const normalized = path.startsWith('/') ? path : `/${path}`;
  return requestJson<T>(`/api/backend${normalized}`, options);
}
