'use client';

import { useCallback, useEffect, useState } from 'react';
import { adminApi } from '@/lib/api/admin';
import type { User } from '@/lib/types/admin';

const PAGE_LIMIT = 200;
const MAX_PAGES = 5;

let cachedMap: Record<string, User> = {};
let directoryLoaded = false;
let inflightPromise: Promise<Record<string, User>> | null = null;

async function loadDirectory(): Promise<Record<string, User>> {
  if (directoryLoaded) return cachedMap;
  if (!inflightPromise) {
    inflightPromise = (async () => {
      const next: Record<string, User> = { ...cachedMap };
      try {
        for (let page = 0; page < MAX_PAGES; page += 1) {
          const res = await adminApi.listUsers({
            limit: PAGE_LIMIT,
            offset: page * PAGE_LIMIT,
          });
          const items = res.items ?? [];
          for (const u of items) {
            next[u.id] = u;
          }
          if (items.length < PAGE_LIMIT || nextCount(next) >= (res.total ?? 0)) {
            break;
          }
        }
        cachedMap = next;
        directoryLoaded = true;
        return cachedMap;
      } catch {
        return cachedMap;
      } finally {
        inflightPromise = null;
      }
    })();
  }
  return inflightPromise;
}

function nextCount(map: Record<string, User>): number {
  return Object.keys(map).length;
}

export function registerUsersInDirectory(users: User[]): void {
  if (users.length === 0) return;
  const next = { ...cachedMap };
  for (const u of users) {
    next[u.id] = u;
  }
  cachedMap = next;
}

export function getCachedUser(userId?: string | null): User | undefined {
  if (!userId) return undefined;
  return cachedMap[userId];
}

export function clearUserDirectoryCache(): void {
  cachedMap = {};
  directoryLoaded = false;
  inflightPromise = null;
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
  const [usersById, setUsersById] = useState<Record<string, User>>(() => cachedMap);

  useEffect(() => {
    let active = true;
    loadDirectory().then((map) => {
      if (active) setUsersById({ ...map });
    });
    return () => {
      active = false;
    };
  }, []);

  const resolveUser = useCallback(
    (userId?: string | null, fallback = '平台用户'): string => {
      if (!userId) return '—';
      const hit = usersById[userId] ?? cachedMap[userId];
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
