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

export function registerUnauthorizedHandler(handler: UnauthorizedHandler | null): void {
  unauthorizedHandler = handler;
}

interface RequestOptions {
  method?: 'GET' | 'POST' | 'PATCH' | 'PUT' | 'DELETE';
  body?: unknown;
  query?: Record<string, string | number | boolean | undefined | null>;
  redirectOnUnauthorized?: boolean;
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
  const { method = 'GET', body, query, redirectOnUnauthorized = true } = options;
  const fullUrl = `${url}${buildQueryString(query)}`;

  const res = await fetch(fullUrl, {
    method,
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
    cache: 'no-store',
  });

  if (res.status === 204) {
    return undefined as T;
  }

  const data = (await res.json().catch(() => null)) as
    | { message?: string; error?: string }
    | null;

  if (!res.ok) {
    if (res.status === 401 && redirectOnUnauthorized && unauthorizedHandler) {
      unauthorizedHandler();
    }
    throw new ApiError(res.status, data?.message ?? '操作未能完成，请稍后重试');
  }

  return data as T;
}

export function adminRequest<T>(path: string, options?: RequestOptions): Promise<T> {
  const normalized = path.startsWith('/') ? path : `/${path}`;
  return requestJson<T>(`/api/backend${normalized}`, options);
}
