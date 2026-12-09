import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { clearMediaUrlCache } from '@/components/chat/message-bubble';
import { clearAvatarUrlCache } from '@/components/ui/avatar-badge';
import {
  clearAuthSession,
  loadStoredSession,
  registerSessionExpiredHandler,
  saveAuthSession,
  saveCachedUser,
} from '@/lib/api/client';
import { yukiApi } from '@/lib/api/yuki';
import { disablePushNotifications } from '@/lib/notifications';
import { clearUserChatCache } from '@/lib/storage/chat-cache';
import type { User, UserSettings } from '@/lib/types/api';

interface AuthContextValue {
  ready: boolean;
  user: User | null;
  login: (identifier: string, password: string) => Promise<void>;
  register: (input: {
    email: string;
    username: string;
    display_name?: string;
    password: string;
  }) => Promise<void>;
  logout: () => Promise<void>;
  updateProfile: (payload: { display_name?: string; settings?: UserSettings }) => Promise<User>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [ready, setReady] = useState(false);
  const [user, setUser] = useState<User | null>(null);
  const userIdRef = useRef<string | null>(null);

  useEffect(() => {
    userIdRef.current = user?.id ?? null;
  }, [user?.id]);

  useEffect(() => {
    registerSessionExpiredHandler(() => {
      const uid = userIdRef.current;
      clearMediaUrlCache();
      clearAvatarUrlCache();
      if (uid) {
        void clearUserChatCache(uid);
      }
      setUser(null);
    });
    return () => registerSessionExpiredHandler(null);
  }, []);

  useEffect(() => {
    let active = true;
    loadStoredSession()
      .then(async (stored) => {
        if (!active) return;
        if (!stored.accessToken && !stored.refreshToken) {
          setUser(null);
          return;
        }
        if (stored.user) {
          setUser(stored.user);
        }
        try {
          const fresh = await yukiApi.getMe();
          if (active) {
            setUser(fresh);
            await saveCachedUser(fresh);
          }
        } catch {
          // 离线启动时保留缓存用户；若是 401 已由拦截器清空会话
        }
      })
      .finally(() => {
        if (active) setReady(true);
      });
    return () => {
      active = false;
    };
  }, []);

  const login = useCallback(async (identifier: string, password: string) => {
    const tokens = await yukiApi.login(identifier, password);
    await saveAuthSession(tokens);
    setUser(tokens.user);
  }, []);

  const register = useCallback(
    async (input: {
      email: string;
      username: string;
      display_name?: string;
      password: string;
    }) => {
      const tokens = await yukiApi.register(input);
      await saveAuthSession(tokens);
      setUser(tokens.user);
    },
    [],
  );

  const logout = useCallback(async () => {
    const uid = userIdRef.current;
    await disablePushNotifications().catch(() => undefined);
    await yukiApi.logout().catch(() => undefined);
    await clearAuthSession();
    clearMediaUrlCache();
    clearAvatarUrlCache();
    if (uid) {
      await clearUserChatCache(uid);
    }
    setUser(null);
  }, []);

  const updateProfile = useCallback(
    async (payload: { display_name?: string; settings?: UserSettings }) => {
      const updated = await yukiApi.updateMe(payload);
      setUser(updated);
      await saveCachedUser(updated);
      return updated;
    },
    [],
  );

  const value = useMemo<AuthContextValue>(
    () => ({ ready, user, login, register, logout, updateProfile }),
    [ready, user, login, register, logout, updateProfile],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error('useAuth must be used inside AuthProvider');
  return ctx;
}
