import AsyncStorage from '@react-native-async-storage/async-storage';
import type { Assistant, Message } from '@/lib/types/api';

const CACHE_PREFIX = 'yuki_chat_cache_v1';

export const MAX_CACHED_MESSAGES_PER_ASSISTANT = 60;

function userNamespace(userId: string): string {
  return `${CACHE_PREFIX}:${userId}:`;
}

function assistantsCacheKey(userId: string): string {
  return `${userNamespace(userId)}assistants`;
}

function messagesCacheKey(userId: string, assistantId: string): string {
  return `${userNamespace(userId)}msgs:${assistantId}`;
}

function sanitizeAssistantsForCache(assistants: Assistant[]): Assistant[] {
  return assistants.map((item) => ({
    ...item,
    // 瞬时在线/输入中状态不持久化，避免冷启动卡在旧状态
    status: 'idle',
  }));
}

function sanitizeMessagesForCache(messages: Message[]): Message[] {
  const confirmed = messages.filter(
    (msg) => !msg._optimistic && !msg._failed && typeof msg.seq === 'number' && msg.seq > 0,
  );
  if (confirmed.length <= MAX_CACHED_MESSAGES_PER_ASSISTANT) {
    return confirmed;
  }
  return confirmed.slice(-MAX_CACHED_MESSAGES_PER_ASSISTANT);
}

export interface HydratedChatCache {
  assistants: Assistant[];
  messagesByAssistant: Record<string, Message[]>;
}

export async function loadChatCache(userId: string): Promise<HydratedChatCache> {
  if (!userId) {
    return { assistants: [], messagesByAssistant: {} };
  }

  try {
    const rawAssistants = await AsyncStorage.getItem(assistantsCacheKey(userId));
    if (!rawAssistants) {
      return { assistants: [], messagesByAssistant: {} };
    }

    const parsedAssistants = JSON.parse(rawAssistants) as unknown;
    if (!Array.isArray(parsedAssistants) || parsedAssistants.length === 0) {
      return { assistants: [], messagesByAssistant: {} };
    }

    const assistants = sanitizeAssistantsForCache(parsedAssistants as Assistant[]);
    const msgKeys = assistants.map((a) => messagesCacheKey(userId, a.id));
    const entries = await AsyncStorage.multiGet(msgKeys);

    const messagesByAssistant: Record<string, Message[]> = {};
    for (let i = 0; i < assistants.length; i += 1) {
      const rawMsgs = entries[i]?.[1];
      if (!rawMsgs) continue;
      try {
        const parsed = JSON.parse(rawMsgs) as unknown;
        if (Array.isArray(parsed) && parsed.length > 0) {
          messagesByAssistant[assistants[i].id] = sanitizeMessagesForCache(parsed as Message[]);
        }
      } catch {
        // 忽略单条损坏缓存
      }
    }

    return { assistants, messagesByAssistant };
  } catch {
    return { assistants: [], messagesByAssistant: {} };
  }
}

export async function saveAssistantsCache(userId: string, assistants: Assistant[]): Promise<void> {
  if (!userId) return;
  try {
    const clean = sanitizeAssistantsForCache(assistants);
    await AsyncStorage.setItem(assistantsCacheKey(userId), JSON.stringify(clean));
  } catch {
    // ignore storage write failures
  }
}

export async function saveAssistantMessagesCache(
  userId: string,
  assistantId: string,
  messages: Message[],
): Promise<void> {
  if (!userId || !assistantId) return;
  try {
    const clean = sanitizeMessagesForCache(messages);
    await AsyncStorage.setItem(messagesCacheKey(userId, assistantId), JSON.stringify(clean));
  } catch {
    // ignore storage write failures
  }
}

export async function deleteAssistantMessagesCache(
  userId: string,
  assistantId: string,
): Promise<void> {
  if (!userId || !assistantId) return;
  try {
    await AsyncStorage.removeItem(messagesCacheKey(userId, assistantId));
  } catch {
    // ignore storage delete failures
  }
}

export async function clearUserChatCache(userId: string): Promise<void> {
  if (!userId) return;
  try {
    const prefix = userNamespace(userId);
    const allKeys = await AsyncStorage.getAllKeys();
    const userKeys = allKeys.filter((k) => k.startsWith(prefix));
    if (userKeys.length > 0) {
      await AsyncStorage.multiRemove(userKeys);
    }
  } catch {
    // ignore cleanup failures
  }
}
