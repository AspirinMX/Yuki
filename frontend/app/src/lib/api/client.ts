import AsyncStorage from '@react-native-async-storage/async-storage';
import { File as ExpoFile, UploadType } from 'expo-file-system';
import * as SecureStore from 'expo-secure-store';
import { Platform } from 'react-native';
import { translateClientError, type BackendErrorBody } from '@/lib/api/error-map';
import type { AuthTokens, User } from '@/lib/types/api';

const KEY_ACCESS = 'yuki_client_access_token';
const KEY_REFRESH = 'yuki_client_refresh_token';
const KEY_USER = 'yuki_client_user_profile';
const KEY_DEVICE = 'yuki_client_device_id';

export const MAX_DIRECT_UPLOAD_BYTES = 20 * 1024 * 1024;
export const MAX_DIRECT_UPLOAD_MB = 20;

export function getLocalFileSize(uri: string): number | null {
  if (Platform.OS === 'web') return null;
  try {
    const normalizedUri = uri.includes('://') ? uri : `file://${uri}`;
    const localFile = new ExpoFile(normalizedUri);
    if (!localFile.exists) return null;
    return typeof localFile.size === 'number' ? localFile.size : null;
  } catch {
    return null;
  }
}

export function validateUploadFileSize(sizeBytes?: number | null): string | null {
  if (typeof sizeBytes !== 'number' || Number.isNaN(sizeBytes)) return null;
  if (sizeBytes <= 0) {
    return '所选文件为空，无法上传';
  }
  if (sizeBytes > MAX_DIRECT_UPLOAD_BYTES) {
    return `文件大小不能超过 ${MAX_DIRECT_UPLOAD_MB} MB，请选择较小的文件`;
  }
  return null;
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

export function getApiBaseUrl(): string {
  const configured = process.env.EXPO_PUBLIC_API_URL?.trim();
  if (configured) {
    return configured.replace(/\/+$/, '');
  }
  if (Platform.OS === 'android') {
    return 'http://10.0.2.2:8080';
  }
  return 'http://localhost:8080';
}

export function getWsBaseUrl(): string {
  const http = getApiBaseUrl();
  if (http.startsWith('https://')) {
    return `wss://${http.slice(8)}`;
  }
  if (http.startsWith('http://')) {
    return `ws://${http.slice(7)}`;
  }
  return http;
}

async function secureGet(key: string): Promise<string | null> {
  if (Platform.OS === 'web') {
    return AsyncStorage.getItem(key);
  }
  return SecureStore.getItemAsync(key);
}

async function secureSet(key: string, value: string): Promise<void> {
  if (Platform.OS === 'web') {
    await AsyncStorage.setItem(key, value);
    return;
  }
  await SecureStore.setItemAsync(key, value);
}

async function secureDelete(key: string): Promise<void> {
  if (Platform.OS === 'web') {
    await AsyncStorage.removeItem(key);
    return;
  }
  await SecureStore.deleteItemAsync(key);
}

let accessTokenMem: string | null = null;
let refreshTokenMem: string | null = null;
let refreshInflight: Promise<AuthTokens | null> | null = null;
let onSessionExpired: (() => void) | null = null;

export function registerSessionExpiredHandler(cb: (() => void) | null): void {
  onSessionExpired = cb;
}

export async function getOrCreateDeviceId(): Promise<string> {
  const existing = await AsyncStorage.getItem(KEY_DEVICE);
  if (existing) return existing;
  const generated = `${Platform.OS}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
  await AsyncStorage.setItem(KEY_DEVICE, generated);
  return generated;
}

export async function saveAuthSession(tokens: AuthTokens): Promise<void> {
  accessTokenMem = tokens.access_token;
  refreshTokenMem = tokens.refresh_token;
  await Promise.all([
    secureSet(KEY_ACCESS, tokens.access_token),
    secureSet(KEY_REFRESH, tokens.refresh_token),
    AsyncStorage.setItem(KEY_USER, JSON.stringify(tokens.user)),
  ]);
}

export async function saveCachedUser(user: User): Promise<void> {
  await AsyncStorage.setItem(KEY_USER, JSON.stringify(user));
}

export async function loadStoredSession(): Promise<{
  accessToken: string | null;
  refreshToken: string | null;
  user: User | null;
}> {
  const [access, refresh, userRaw] = await Promise.all([
    secureGet(KEY_ACCESS),
    secureGet(KEY_REFRESH),
    AsyncStorage.getItem(KEY_USER),
  ]);
  accessTokenMem = access;
  refreshTokenMem = refresh;
  let user: User | null = null;
  if (userRaw) {
    try {
      user = JSON.parse(userRaw) as User;
    } catch {
      user = null;
    }
  }
  return { accessToken: access, refreshToken: refresh, user };
}

export async function clearAuthSession(): Promise<void> {
  accessTokenMem = null;
  refreshTokenMem = null;
  await Promise.all([
    secureDelete(KEY_ACCESS),
    secureDelete(KEY_REFRESH),
    AsyncStorage.removeItem(KEY_USER),
  ]);
}

async function rotateRefreshToken(): Promise<AuthTokens | null> {
  const token = refreshTokenMem ?? (await secureGet(KEY_REFRESH));
  if (!token) return null;

  if (!refreshInflight) {
    refreshInflight = fetch(`${getApiBaseUrl()}/api/v1/auth/refresh`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ refresh_token: token }),
    })
      .then(async (res) => {
        if (!res.ok) return null;
        const rotated = (await res.json()) as AuthTokens;
        if (!rotated.access_token) return null;
        await saveAuthSession(rotated);
        return rotated;
      })
      .catch(() => null)
      .finally(() => {
        refreshInflight = null;
      });
  }

  return refreshInflight;
}

interface RequestOptions {
  method?: 'GET' | 'POST' | 'PATCH' | 'PUT' | 'DELETE';
  body?: unknown;
  query?: Record<string, string | number | boolean | undefined | null>;
  auth?: boolean;
}

function buildUrl(path: string, query?: RequestOptions['query']): string {
  const normalized = path.startsWith('/') ? path : `/${path}`;
  const base = `${getApiBaseUrl()}/api/v1${normalized}`;
  if (!query) return base;
  const params = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) {
    if (v === undefined || v === null || v === '') continue;
    params.set(k, String(v));
  }
  const qs = params.toString();
  return qs ? `${base}?${qs}` : base;
}

export async function apiRequest<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const { method = 'GET', body, query, auth = true } = options;
  const url = buildUrl(path, query);

  const perform = async (token: string | null) => {
    const headers: Record<string, string> = {};
    if (auth && token) {
      headers.Authorization = `Bearer ${token}`;
    }
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json';
    }
    return fetch(url, {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  };

  let token = auth ? (accessTokenMem ?? (await secureGet(KEY_ACCESS))) : null;
  let res: Response;
  try {
    res = await perform(token);
  } catch {
    throw new ApiError(0, '无法连接网络，请检查网络连接');
  }

  if (auth && res.status === 401) {
    const rotated = await rotateRefreshToken();
    if (rotated) {
      token = rotated.access_token;
      try {
        res = await perform(token);
      } catch {
        throw new ApiError(0, '无法连接网络，请检查网络连接');
      }
    }
  }

  if (res.status === 204) {
    return undefined as T;
  }

  const parsed = (await res.json().catch(() => null)) as BackendErrorBody | T | null;

  if (!res.ok) {
    if (auth && res.status === 401) {
      await clearAuthSession();
      onSessionExpired?.();
    }
    throw new ApiError(res.status, translateClientError(res.status, parsed as BackendErrorBody | null));
  }

  return parsed as T;
}

function parseJsonSafe(raw: string): unknown {
  if (!raw) return null;
  try {
    return JSON.parse(raw);
  } catch {
    return null;
  }
}

export async function apiUploadMultipart<T>(
  path: string,
  file: { uri: string; name: string; mimeType: string },
): Promise<T> {
  const url = buildUrl(path);
  const mimeType = file.mimeType?.trim() || 'application/octet-stream';

  if (Platform.OS === 'web') {
    const localResp = await fetch(file.uri).catch(() => null);
    if (!localResp) {
      throw new ApiError(0, '读取本地文件失败，请重试');
    }
    const blob = await localResp.blob();
    const sizeErr = validateUploadFileSize(blob.size);
    if (sizeErr) {
      throw new ApiError(413, sizeErr);
    }

    const runWebUpload = async (token: string | null) => {
      const formData = new FormData();
      formData.append('file', blob, file.name);
      return fetch(url, {
        method: 'POST',
        headers: token ? { Authorization: `Bearer ${token}` } : undefined,
        body: formData,
      });
    };

    let token = accessTokenMem ?? (await secureGet(KEY_ACCESS));
    let res: Response;
    try {
      res = await runWebUpload(token);
    } catch {
      throw new ApiError(0, '文件上传失败，请检查网络连接');
    }

    if (res.status === 401) {
      const rotated = await rotateRefreshToken();
      if (rotated) {
        token = rotated.access_token;
        try {
          res = await runWebUpload(token);
        } catch {
          throw new ApiError(0, '文件上传失败，请检查网络连接');
        }
      }
    }

    const parsed = (await res.json().catch(() => null)) as BackendErrorBody | T | null;
    if (!res.ok) {
      if (res.status === 401) {
        await clearAuthSession();
        onSessionExpired?.();
      }
      throw new ApiError(
        res.status,
        translateClientError(res.status, parsed as BackendErrorBody | null),
      );
    }
    return parsed as T;
  }

  // 原生端（Android / iOS）：Expo SDK 58 全局 WinterCG fetch 拒绝 RN 旧式 { uri, name, type }
  // FormData，统一使用 expo-file-system 原生流式 Multipart 上传（支持 file:// 与 Android content://）。
  const normalizedUri = file.uri.includes('://') ? file.uri : `file://${file.uri}`;
  const nativeSize = getLocalFileSize(normalizedUri);
  const nativeSizeErr = validateUploadFileSize(nativeSize);
  if (nativeSizeErr) {
    throw new ApiError(413, nativeSizeErr);
  }

  const runNativeUpload = async (token: string | null) => {
    const localFile = new ExpoFile(normalizedUri);
    return localFile.upload(url, {
      httpMethod: 'POST',
      uploadType: UploadType.MULTIPART,
      fieldName: 'file',
      mimeType,
      headers: token ? { Authorization: `Bearer ${token}` } : undefined,
    });
  };

  let token = accessTokenMem ?? (await secureGet(KEY_ACCESS));
  let res: { status: number; body: string };
  try {
    res = await runNativeUpload(token);
  } catch {
    throw new ApiError(0, '文件上传失败，请检查网络连接');
  }

  if (res.status === 401) {
    const rotated = await rotateRefreshToken();
    if (rotated) {
      token = rotated.access_token;
      try {
        res = await runNativeUpload(token);
      } catch {
        throw new ApiError(0, '文件上传失败，请检查网络连接');
      }
    }
  }

  const parsed = parseJsonSafe(res.body) as BackendErrorBody | T | null;
  if (res.status < 200 || res.status >= 300) {
    if (res.status === 401) {
      await clearAuthSession();
      onSessionExpired?.();
    }
    throw new ApiError(
      res.status,
      translateClientError(res.status, parsed as BackendErrorBody | null),
    );
  }
  return parsed as T;
}
