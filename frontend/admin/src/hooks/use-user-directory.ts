'use client';

import { useCallback, useEffect, useState } from 'react';
import { adminApi } from '@/lib/api/admin';
import type { User } from '@/lib/types/admin';

let cachedMap: Record<string, User> | null = null;
let inflightPromise: Promise<Record<string, User>> | null = null;

async function loadDirectory(): Promise<Record<string, User>> {
  if (cachedMap) return cachedMap;
  if (!inflightPromise) {
    inflightPromise = adminApi
      .listUsers({ limit: 200, offset: 0 })
      .then((res) => {
        const next: Record<string, User> = {};
        for (const u of res.items ?? []) {
          next[u.id] = u;
        }
        cachedMap = next;
        return next;
      })
      .catch(() => ({}))
      .finally(() => {
        inflightPromise = null;
      });
  }
  return inflightPromise;
}

export function registerUsersInDirectory(users: User[]): void {
  if (!cachedMap) {
    cachedMap = {};
  }
  for (const u of users) {
    cachedMap[u.id] = u;
  }
}

export function formatUserLabel(user?: User | null, fallback = '平台用户'): string {
  if (!user) return fallback;
  const name = user.display_name?.trim() || user.username;
  if (user.username && name !== user.username) {
    return `${name} (@${user.username})`;
  }
  return name || user.email || fallback;
}

export function useUserDirectory() {
  const [usersById, setUsersById] = useState<Record<string, User>>(() => cachedMap ?? {});

  useEffect(() => {
    let active = true;
    loadDirectory().then((map) => {
      if (active) setUsersById(map);
    });
    return () => {
      active = false;
    };
  }, []);

  const resolveUser = useCallback(
    (userId?: string | null, fallback = '平台用户'): string => {
      if (!userId) return '—';
      const hit = usersById[userId];
      return formatUserLabel(hit, fallback);
    },
    [usersById],
  );

  const upsertUsers = useCallback((users: User[]) => {
    registerUsersInDirectory(users);
    setUsersById((prev) => {
      const next = { ...prev };
      for (const u of users) {
        next[u.id] = u;
      }
      return next;
    });
  }, []);

  return { usersById, resolveUser, upsertUsers };
}
