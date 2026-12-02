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
import { AppState } from 'react-native';
import { dotApi } from '@/lib/api/dot';
import type {
  Assistant,
  AssistantStatus,
  Message,
  MessagePart,
  WSEnvelope,
} from '@/lib/types/api';
import { DotWsClient, type WsConnectionState } from '@/lib/ws/client';
import { useAuth } from '@/stores/auth-store';

export interface ActiveRunMeta {
  runId: string;
  toolName?: string | null;
}

interface ChatContextValue {
  assistants: Assistant[];
  bootstrapping: boolean;
  wsState: WsConnectionState;
  totalUnread: number;
  messagesByAssistant: Record<string, Message[]>;
  activeRuns: Record<string, ActiveRunMeta>;
  refreshBootstrap: () => Promise<void>;
  loadMessages: (assistantId: string, beforeSeq?: number) => Promise<Message[]>;
  sendMessage: (
    assistantId: string,
    text: string,
    parts?: MessagePart[],
    replyToSeq?: number,
  ) => Promise<Message>;
  retryMessage: (assistantId: string, optimisticId: string) => Promise<void>;
  markRead: (assistantId: string, seq: number) => void;
  cancelActiveRun: (assistantId: string) => Promise<void>;
  resetConversation: (assistantId: string) => Promise<void>;
  upsertAssistantLocal: (assistant: Assistant) => void;
  removeAssistantLocal: (assistantId: string) => void;
  setActiveChatId: (assistantId: string | null) => void;
}

const ChatContext = createContext<ChatContextValue | null>(null);

function mergeMessages(existing: Message[], incoming: Message[]): Message[] {
  const byKey = new Map<string, Message>();
  for (const msg of existing) {
    const key = msg.client_msg_id ? `cid:${msg.client_msg_id}` : `id:${msg.id}`;
    byKey.set(key, msg);
  }
  for (const msg of incoming) {
    const key = msg.client_msg_id ? `cid:${msg.client_msg_id}` : `id:${msg.id}`;
    byKey.set(key, msg);
  }
  return Array.from(byKey.values()).sort((a, b) => {
    if (a.seq !== b.seq) return a.seq - b.seq;
    return new Date(a.created_at).getTime() - new Date(b.created_at).getTime();
  });
}

function sortAssistants(list: Assistant[]): Assistant[] {
  return [...list].sort((a, b) => {
    if (a.pinned !== b.pinned) return a.pinned ? -1 : 1;
    const tA = a.last_message_at ? new Date(a.last_message_at).getTime() : new Date(a.created_at).getTime();
    const tB = b.last_message_at ? new Date(b.last_message_at).getTime() : new Date(b.created_at).getTime();
    return tB - tA;
  });
}

export function ChatProvider({ children }: { children: ReactNode }) {
  const { user } = useAuth();
  const [assistants, setAssistants] = useState<Assistant[]>([]);
  const [bootstrapping, setBootstrapping] = useState(false);
  const [wsState, setWsState] = useState<WsConnectionState>('disconnected');
  const [messagesByAssistant, setMessagesByAssistant] = useState<Record<string, Message[]>>({});
  const [activeRuns, setActiveRuns] = useState<Record<string, ActiveRunMeta>>({});

  const wsRef = useRef<DotWsClient | null>(null);
  const activeChatRef = useRef<string | null>(null);
  const assistantsRef = useRef<Assistant[]>([]);
  useEffect(() => {
    assistantsRef.current = assistants;
  }, [assistants]);

  const setActiveChatId = useCallback((assistantId: string | null) => {
    activeChatRef.current = assistantId;
  }, []);

  const refreshBootstrap = useCallback(async () => {
    setBootstrapping(true);
    try {
      const payload = await dotApi.syncBootstrap();
      setAssistants(sortAssistants(payload.assistants ?? []));
    } finally {
      setBootstrapping(false);
    }
  }, []);

  const syncMissedDeltas = useCallback(async () => {
    const cursors: Record<string, number> = {};
    for (const a of assistantsRef.current) {
      cursors[a.id] = a.last_seq;
    }
    try {
      const res = await dotApi.syncDelta(cursors);
      const deltas = res.deltas ?? [];
      if (deltas.length === 0) return;

      setMessagesByAssistant((prev) => {
        const next = { ...prev };
        for (const d of deltas) {
          if (d.messages && d.messages.length > 0) {
            next[d.assistant_id] = mergeMessages(next[d.assistant_id] ?? [], d.messages);
          }
        }
        return next;
      });

      setAssistants((prev) =>
        sortAssistants(
          prev.map((a) => {
            const hit = deltas.find((d) => d.assistant_id === a.id);
            if (!hit) return a;
            const latestMsg =
              hit.messages && hit.messages.length > 0
                ? hit.messages[hit.messages.length - 1]
                : a.last_message;
            return {
              ...a,
              last_seq: Math.max(a.last_seq, hit.last_seq),
              last_read_seq: Math.max(a.last_read_seq, hit.last_read_seq),
              unread_count: hit.unread_count,
              last_message: latestMsg,
              last_message_at: latestMsg?.created_at ?? a.last_message_at,
            };
          }),
        ),
      );
    } catch {
      // ignore background delta errors
    }
  }, []);

  const handleWsEvent = useCallback((evt: WSEnvelope) => {
    const aid = evt.assistant_id;
    const data = evt.data ?? {};

    if (evt.type === 'message.created' && aid) {
      const msg = data as unknown as Message;
      if (!msg || !msg.id) return;

      setMessagesByAssistant((prev) => ({
        ...prev,
        [aid]: mergeMessages(prev[aid] ?? [], [msg]),
      }));

      const isViewing = activeChatRef.current === aid;
      setAssistants((prev) =>
        sortAssistants(
          prev.map((a) => {
            if (a.id !== aid) return a;
            const unreadDelta = msg.role === 'assistant' && !isViewing ? 1 : 0;
            return {
              ...a,
              last_seq: Math.max(a.last_seq, msg.seq),
              last_message: msg,
              last_message_at: msg.created_at,
              unread_count: isViewing ? 0 : a.unread_count + unreadDelta,
            };
          }),
        ),
      );

      if (isViewing && msg.seq > 0) {
        wsRef.current?.sendAckRead(aid, msg.seq);
      }
      return;
    }

    if (evt.type === 'assistant.status' && aid) {
      const status = (data.status as AssistantStatus | undefined) ?? 'idle';
      setAssistants((prev) =>
        prev.map((a) => (a.id === aid ? { ...a, status } : a)),
      );
      if (status === 'idle') {
        setActiveRuns((prev) => {
          if (!prev[aid]) return prev;
          const next = { ...prev };
          delete next[aid];
          return next;
        });
      }
      return;
    }

    if (evt.type === 'assistant.unread_updated' && aid) {
      const unread = typeof data.unread_count === 'number' ? data.unread_count : undefined;
      const readSeq = typeof data.last_read_seq === 'number' ? data.last_read_seq : undefined;
      setAssistants((prev) =>
        prev.map((a) =>
          a.id === aid
            ? {
                ...a,
                unread_count: unread ?? a.unread_count,
                last_read_seq: readSeq ?? a.last_read_seq,
              }
            : a,
        ),
      );
      return;
    }

    if (evt.type === 'run.started' && aid) {
      const runId = typeof data.run_id === 'string' ? data.run_id : '';
      if (runId) {
        setActiveRuns((prev) => ({ ...prev, [aid]: { runId, toolName: null } }));
      }
      return;
    }

    if (evt.type === 'run.tool.started' && aid) {
      const toolName = typeof data.tool_name === 'string' ? data.tool_name : null;
      const runId = typeof data.run_id === 'string' ? data.run_id : '';
      setActiveRuns((prev) => ({
        ...prev,
        [aid]: { runId: runId || prev[aid]?.runId || '', toolName },
      }));
      return;
    }

    if (evt.type === 'run.tool.finished' && aid) {
      setActiveRuns((prev) => {
        if (!prev[aid]) return prev;
        return { ...prev, [aid]: { ...prev[aid], toolName: null } };
      });
      return;
    }

    if (
      (evt.type === 'run.completed' ||
        evt.type === 'run.failed' ||
        evt.type === 'run.cancelled' ||
        evt.type === 'run.force_stopped') &&
      aid
    ) {
      setActiveRuns((prev) => {
        if (!prev[aid]) return prev;
        const next = { ...prev };
        delete next[aid];
        return next;
      });
      setAssistants((prev) =>
        prev.map((a) => (a.id === aid ? { ...a, status: 'idle' } : a)),
      );
    }
  }, []);

  useEffect(() => {
    if (!user) {
      wsRef.current?.stop();
      wsRef.current = null;
      return;
    }

    let active = true;
    dotApi
      .syncBootstrap()
      .then((payload) => {
        if (active) {
          setAssistants(sortAssistants(payload.assistants ?? []));
        }
      })
      .catch(() => undefined);

    const ws = new DotWsClient({
      onEvent: handleWsEvent,
      onStateChange: setWsState,
      onReconnected: () => {
        void syncMissedDeltas();
      },
    });
    wsRef.current = ws;
    ws.start();

    const appSub = AppState.addEventListener('change', (nextState) => {
      if (nextState === 'active') {
        void syncMissedDeltas();
      }
    });

    return () => {
      active = false;
      appSub.remove();
      ws.stop();
      wsRef.current = null;
      setAssistants([]);
      setMessagesByAssistant({});
      setActiveRuns({});
      setWsState('disconnected');
    };
  }, [user, handleWsEvent, syncMissedDeltas]);

  const loadMessages = useCallback(async (assistantId: string, beforeSeq?: number) => {
    const res = await dotApi.listMessages(assistantId, {
      before_seq: beforeSeq,
      limit: 40,
    });
    const list = res.items ?? [];
    setMessagesByAssistant((prev) => ({
      ...prev,
      [assistantId]: mergeMessages(prev[assistantId] ?? [], list),
    }));
    return list;
  }, []);

  const sendMessage = useCallback(
    async (assistantId: string, text: string, parts?: MessagePart[], replyToSeq?: number) => {
      const clientMsgId = `m-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 9)}`;
      const currentMsgs = messagesByAssistant[assistantId] ?? [];
      const maxSeq = currentMsgs.reduce((acc, m) => Math.max(acc, m.seq), 0);
      const nowIso = new Date().toISOString();

      const optimistic: Message = {
        id: clientMsgId,
        user_id: user?.id ?? '',
        assistant_id: assistantId,
        seq: maxSeq + 0.5,
        client_msg_id: clientMsgId,
        role: 'user',
        sender_type: 'user',
        content_text: text,
        parts: parts && parts.length > 0 ? parts : [{ type: 'text', text }],
        reply_to_seq: replyToSeq ?? null,
        created_at: nowIso,
        updated_at: nowIso,
        _optimistic: true,
      };

      setMessagesByAssistant((prev) => ({
        ...prev,
        [assistantId]: mergeMessages(prev[assistantId] ?? [], [optimistic]),
      }));

      try {
        const persisted = await dotApi.sendMessage(assistantId, {
          client_msg_id: clientMsgId,
          content_text: text,
          parts,
          reply_to_seq: replyToSeq,
        });
        setMessagesByAssistant((prev) => ({
          ...prev,
          [assistantId]: mergeMessages(prev[assistantId] ?? [], [persisted]),
        }));
        setAssistants((prev) =>
          sortAssistants(
            prev.map((a) =>
              a.id === assistantId
                ? {
                    ...a,
                    last_seq: Math.max(a.last_seq, persisted.seq),
                    last_message: persisted,
                    last_message_at: persisted.created_at,
                  }
                : a,
            ),
          ),
        );
        return persisted;
      } catch (err) {
        setMessagesByAssistant((prev) => ({
          ...prev,
          [assistantId]: (prev[assistantId] ?? []).map((m) =>
            m.client_msg_id === clientMsgId ? { ...m, _failed: true } : m,
          ),
        }));
        throw err;
      }
    },
    [messagesByAssistant, user?.id],
  );

  const retryMessage = useCallback(
    async (assistantId: string, optimisticId: string) => {
      const failed = (messagesByAssistant[assistantId] ?? []).find((m) => m.id === optimisticId);
      if (!failed || !failed.client_msg_id) return;

      setMessagesByAssistant((prev) => ({
        ...prev,
        [assistantId]: (prev[assistantId] ?? []).map((m) =>
          m.id === optimisticId ? { ...m, _failed: false } : m,
        ),
      }));

      try {
        const persisted = await dotApi.sendMessage(assistantId, {
          client_msg_id: failed.client_msg_id,
          content_text: failed.content_text,
          parts: failed.parts,
          reply_to_seq: failed.reply_to_seq ?? undefined,
        });
        setMessagesByAssistant((prev) => ({
          ...prev,
          [assistantId]: mergeMessages(prev[assistantId] ?? [], [persisted]),
        }));
      } catch {
        setMessagesByAssistant((prev) => ({
          ...prev,
          [assistantId]: (prev[assistantId] ?? []).map((m) =>
            m.id === optimisticId ? { ...m, _failed: true } : m,
          ),
        }));
      }
    },
    [messagesByAssistant],
  );

  const markRead = useCallback((assistantId: string, seq: number) => {
    if (seq <= 0) return;
    setAssistants((prev) =>
      prev.map((a) =>
        a.id === assistantId
          ? { ...a, last_read_seq: Math.max(a.last_read_seq, seq), unread_count: 0 }
          : a,
      ),
    );
    wsRef.current?.sendAckRead(assistantId, seq);
    dotApi.markRead(assistantId, seq).catch(() => undefined);
  }, []);

  const cancelActiveRun = useCallback(
    async (assistantId: string) => {
      const meta = activeRuns[assistantId];
      if (!meta?.runId) return;
      await dotApi.cancelRun(meta.runId);
    },
    [activeRuns],
  );

  const resetConversation = useCallback(async (assistantId: string) => {
    const res = await dotApi.resetContext(assistantId);
    if (res.message) {
      setMessagesByAssistant((prev) => ({
        ...prev,
        [assistantId]: mergeMessages(prev[assistantId] ?? [], [res.message]),
      }));
    }
  }, []);

  const upsertAssistantLocal = useCallback((assistant: Assistant) => {
    setAssistants((prev) => {
      const exists = prev.some((a) => a.id === assistant.id);
      const next = exists
        ? prev.map((a) => (a.id === assistant.id ? { ...a, ...assistant } : a))
        : [assistant, ...prev];
      return sortAssistants(next);
    });
  }, []);

  const removeAssistantLocal = useCallback((assistantId: string) => {
    setAssistants((prev) => prev.filter((a) => a.id !== assistantId));
    setMessagesByAssistant((prev) => {
      const next = { ...prev };
      delete next[assistantId];
      return next;
    });
  }, []);

  const totalUnread = useMemo(
    () => assistants.reduce((sum, a) => sum + (a.archived ? 0 : Math.max(0, a.unread_count || 0)), 0),
    [assistants],
  );

  const value = useMemo<ChatContextValue>(
    () => ({
      assistants,
      bootstrapping,
      wsState,
      totalUnread,
      messagesByAssistant,
      activeRuns,
      refreshBootstrap,
      loadMessages,
      sendMessage,
      retryMessage,
      markRead,
      cancelActiveRun,
      resetConversation,
      upsertAssistantLocal,
      removeAssistantLocal,
      setActiveChatId,
    }),
    [
      assistants,
      bootstrapping,
      wsState,
      totalUnread,
      messagesByAssistant,
      activeRuns,
      refreshBootstrap,
      loadMessages,
      sendMessage,
      retryMessage,
      markRead,
      cancelActiveRun,
      resetConversation,
      upsertAssistantLocal,
      removeAssistantLocal,
      setActiveChatId,
    ],
  );

  return <ChatContext.Provider value={value}>{children}</ChatContext.Provider>;
}

export function useChat() {
  const ctx = useContext(ChatContext);
  if (!ctx) throw new Error('useChat must be used inside ChatProvider');
  return ctx;
}
