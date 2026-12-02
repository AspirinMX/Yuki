import { Image } from 'expo-image';
import { useLocalSearchParams, useRouter } from 'expo-router';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ActivityIndicator,
  FlatList,
  KeyboardAvoidingView,
  Modal,
  Platform,
  Pressable,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { GlassComposer } from '@/components/chat/glass-composer';
import { MessageBubble } from '@/components/chat/message-bubble';
import { GlassStage } from '@/components/glass/glass-stage';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { LiveIsland } from '@/components/glass/live-island';
import { AppIcon } from '@/components/ui/app-icon';
import { AvatarBadge } from '@/components/ui/avatar-badge';
import { dotApi } from '@/lib/api/dot';
import { formatAssistantLiveStatus } from '@/lib/formatters/chat';
import type { Assistant, Message, MessagePart } from '@/lib/types/api';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii } from '@/theme/tokens';

export default function ChatScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const assistantId = Array.isArray(id) ? id[0] : id;
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const { palette } = useAppTheme();

  const {
    assistants,
    wsState,
    messagesByAssistant,
    activeRuns,
    loadMessages,
    sendMessage,
    retryMessage,
    markRead,
    cancelActiveRun,
    resetConversation,
    upsertAssistantLocal,
    setActiveChatId,
  } = useChat();

  const [fallbackAssistant, setFallbackAssistant] = useState<Assistant | null>(null);
  const [loadingInitial, setLoadingInitial] = useState(true);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [hasMoreOlder, setHasMoreOlder] = useState(true);
  const [stopping, setStopping] = useState(false);
  const [previewUrl, setPreviewUrl] = useState<string | null>(null);
  const [toastText, setToastText] = useState<string | null>(null);

  const listRef = useRef<FlatList<Message>>(null);
  const toastTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const showToast = useCallback((msg: string) => {
    setToastText(msg);
    if (toastTimer.current) clearTimeout(toastTimer.current);
    toastTimer.current = setTimeout(() => setToastText(null), 2200);
  }, []);

  const assistant = useMemo(
    () => assistants.find((a) => a.id === assistantId) ?? fallbackAssistant,
    [assistants, assistantId, fallbackAssistant],
  );

  const messages = useMemo(
    () => (assistantId ? (messagesByAssistant[assistantId] ?? []) : []),
    [assistantId, messagesByAssistant],
  );

  // 倒序用于 inverted FlatList（天然贴底，新消息零跳动）
  const invertedMessages = useMemo(() => [...messages].reverse(), [messages]);

  useEffect(() => {
    if (!assistantId) return;
    setActiveChatId(assistantId);
    return () => {
      setActiveChatId(null);
      if (toastTimer.current) clearTimeout(toastTimer.current);
    };
  }, [assistantId, setActiveChatId]);

  useEffect(() => {
    if (!assistantId) return;
    let active = true;

    const ensureAssistant = assistants.some((a) => a.id === assistantId)
      ? Promise.resolve()
      : dotApi
          .getAssistant(assistantId)
          .then((a) => {
            if (active) {
              setFallbackAssistant(a);
              upsertAssistantLocal(a);
            }
          })
          .catch(() => undefined);

    Promise.all([ensureAssistant, loadMessages(assistantId)])
      .then(([, loaded]) => {
        if (!active) return;
        if (loaded.length < 40) setHasMoreOlder(false);
        const latestSeq = loaded.reduce((acc, m) => Math.max(acc, m.seq), 0);
        if (latestSeq > 0) {
          markRead(assistantId, latestSeq);
        }
      })
      .finally(() => {
        if (active) setLoadingInitial(false);
      });

    return () => {
      active = false;
    };
  }, [assistantId, assistants, loadMessages, markRead, upsertAssistantLocal]);

  const handleLoadOlder = async () => {
    if (!assistantId || loadingOlder || !hasMoreOlder || messages.length === 0) return;
    const oldestSeq = messages[0]?.seq;
    if (!oldestSeq || oldestSeq <= 1) {
      setHasMoreOlder(false);
      return;
    }
    setLoadingOlder(true);
    try {
      const older = await loadMessages(assistantId, Math.floor(oldestSeq));
      if (older.length < 40) setHasMoreOlder(false);
    } finally {
      setLoadingOlder(false);
    }
  };

  const handleSend = async (text: string, parts: MessagePart[]) => {
    if (!assistantId) return;
    try {
      await sendMessage(assistantId, text, parts);
    } catch {
      showToast('发送失败，轻点红色图标可重试');
    }
  };

  const handleNewTopic = async () => {
    if (!assistantId) return;
    try {
      await resetConversation(assistantId);
      showToast('已开启新话题');
    } catch {
      showToast('操作失败，请稍后再试');
    }
  };

  const handleStop = async () => {
    if (!assistantId) return;
    setStopping(true);
    try {
      await cancelActiveRun(assistantId);
    } catch {
      showToast('停止失败，请稍后重试');
    } finally {
      setStopping(false);
    }
  };

  const activeRun = assistantId ? activeRuns[assistantId] : undefined;
  const liveLabel = formatAssistantLiveStatus(assistant?.status, activeRun?.toolName);
  const islandVisible = Boolean(liveLabel) || wsState === 'reconnecting';
  const islandText = liveLabel || '重新连接中…';
  const islandTone = liveLabel ? 'accent' : 'warning';

  const topHeaderHeight = insets.top + 68;

  const overlay = (
    <View style={StyleSheet.absoluteFill} pointerEvents="box-none">
      {/* 顶部悬浮导航岛 + 灵动状态岛 */}
      <View
        pointerEvents="box-none"
        style={[styles.topOverlay, { paddingTop: insets.top + 8 }]}
      >
        <View style={styles.navBarRow} pointerEvents="box-none">
          <JellyPressable compact onPress={() => router.back()}>
            <LiquidGlassSurface
              variant="island"
              radius={Radii.pill}
              floating
              contentStyle={styles.navCircle}
            >
              <AppIcon name="back" size={20} color={palette.text} />
            </LiquidGlassSurface>
          </JellyPressable>

          <JellyPressable
            onPress={() => {
              if (assistantId) {
                router.push({ pathname: '/assistant/[id]', params: { id: assistantId } });
              }
            }}
            style={styles.centerPillWrap}
          >
            <LiquidGlassSurface
              variant="island"
              radius={Radii.pill}
              floating
              interactive
              contentStyle={styles.centerPillInner}
            >
              <AvatarBadge
                name={assistant?.name ?? '助手'}
                seed={assistantId}
                size={32}
                online={Boolean(liveLabel)}
                dotColor={palette.accent}
              />
              <View style={styles.titleMeta}>
                <Text numberOfLines={1} style={[styles.navName, { color: palette.text }]}>
                  {assistant?.name ?? '对话'}
                </Text>
                <Text
                  numberOfLines={1}
                  style={[
                    styles.navSub,
                    { color: liveLabel ? palette.accent : palette.textSecondary },
                  ]}
                >
                  {liveLabel || '在线'}
                </Text>
              </View>
            </LiquidGlassSurface>
          </JellyPressable>

          <JellyPressable
            compact
            onPress={() => {
              if (assistantId) {
                router.push({
                  pathname: '/assistant/[id]/schedules',
                  params: { id: assistantId },
                });
              }
            }}
          >
            <LiquidGlassSurface
              variant="island"
              radius={Radii.pill}
              floating
              contentStyle={styles.navCircle}
            >
              <AppIcon name="clock" size={19} color={palette.text} />
            </LiquidGlassSurface>
          </JellyPressable>
        </View>

        <LiveIsland
          visible={islandVisible}
          label={islandText}
          tone={islandTone}
          canStop={Boolean(activeRun?.runId)}
          stopping={stopping}
          onStop={() => void handleStop()}
        />

        {toastText ? (
          <View style={styles.toastWrap} pointerEvents="none">
            <LiquidGlassSurface
              variant="chip"
              radius={Radii.pill}
              floating
              contentStyle={styles.toastInner}
            >
              <Text style={[styles.toastText, { color: palette.text }]}>{toastText}</Text>
            </LiquidGlassSurface>
          </View>
        ) : null}
      </View>

      {/* 底部悬浮液态玻璃输入岛 */}
      <KeyboardAvoidingView
        behavior={Platform.OS === 'ios' ? 'padding' : 'height'}
        pointerEvents="box-none"
        style={styles.bottomDock}
      >
        <GlassComposer
          bottomInset={insets.bottom}
          onSend={handleSend}
          onNewTopic={() => void handleNewTopic()}
          onOpenSchedules={() => {
            if (assistantId) {
              router.push({
                pathname: '/assistant/[id]/schedules',
                params: { id: assistantId },
              });
            }
          }}
          onError={showToast}
        />
      </KeyboardAvoidingView>
    </View>
  );

  return (
    <GlassStage overlay={overlay}>
      <KeyboardAvoidingView
        behavior={Platform.OS === 'ios' ? 'padding' : 'height'}
        style={styles.flex}
      >
        {loadingInitial && messages.length === 0 ? (
          <View style={styles.centerLoading}>
            <ActivityIndicator size="small" color={palette.accent} />
          </View>
        ) : (
          <FlatList
            ref={listRef}
            data={invertedMessages}
            inverted
            keyExtractor={(item) => item.id}
            keyboardDismissMode="interactive"
            onEndReached={() => void handleLoadOlder()}
            onEndReachedThreshold={0.25}
            contentContainerStyle={{
              paddingTop: insets.bottom + 92,
              paddingBottom: topHeaderHeight + 30,
              flexGrow: 1,
            }}
            ListFooterComponent={
              loadingOlder ? (
                <View style={styles.olderSpinner}>
                  <ActivityIndicator size="small" color={palette.textTertiary} />
                </View>
              ) : undefined
            }
            renderItem={({ item, index }) => {
              // 在 inverted 列表中，index + 1 是更早一条，index - 1 是更晚一条
              const earlier = invertedMessages[index + 1];
              const later = invertedMessages[index - 1];
              const prevSameSender =
                Boolean(earlier) &&
                earlier.role === item.role &&
                earlier.role !== 'system_event';
              const nextSameSender =
                Boolean(later) &&
                later.role === item.role &&
                later.role !== 'system_event';

              return (
                <MessageBubble
                  message={item}
                  prevSameSender={prevSameSender}
                  nextSameSender={nextSameSender}
                  onPreviewImage={(url) => setPreviewUrl(url)}
                  onRetry={
                    assistantId ? (optId) => void retryMessage(assistantId, optId) : undefined
                  }
                  onCopied={() => showToast('已复制消息')}
                />
              );
            }}
          />
        )}
      </KeyboardAvoidingView>

      <Modal
        visible={previewUrl !== null}
        transparent
        animationType="fade"
        statusBarTranslucent
        onRequestClose={() => setPreviewUrl(null)}
      >
        <Pressable style={styles.lightboxBackdrop} onPress={() => setPreviewUrl(null)}>
          {previewUrl ? (
            <Image
              source={{ uri: previewUrl }}
              style={styles.lightboxImage}
              contentFit="contain"
            />
          ) : null}
        </Pressable>
      </Modal>
    </GlassStage>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  centerLoading: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
  },
  olderSpinner: {
    paddingVertical: 14,
    alignItems: 'center',
  },
  topOverlay: {
    position: 'absolute',
    top: 0,
    left: 0,
    right: 0,
    paddingHorizontal: 14,
    zIndex: 20,
  },
  navBarRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 10,
  },
  navCircle: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  centerPillWrap: {
    flex: 1,
    maxWidth: 260,
  },
  centerPillInner: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 9,
    paddingLeft: 5,
    paddingRight: 14,
    paddingVertical: 5,
  },
  titleMeta: {
    flex: 1,
  },
  navName: {
    fontSize: 15,
    fontWeight: '700',
  },
  navSub: {
    fontSize: 11.5,
    fontWeight: '500',
  },
  toastWrap: {
    alignItems: 'center',
    marginTop: 8,
  },
  toastInner: {
    paddingHorizontal: 14,
    paddingVertical: 6,
  },
  toastText: {
    fontSize: 12.5,
    fontWeight: '600',
  },
  bottomDock: {
    position: 'absolute',
    left: 0,
    right: 0,
    bottom: 0,
    justifyContent: 'flex-end',
  },
  lightboxBackdrop: {
    flex: 1,
    backgroundColor: 'rgba(0,0,0,0.9)',
    alignItems: 'center',
    justifyContent: 'center',
    padding: 16,
  },
  lightboxImage: {
    width: '100%',
    height: '82%',
  },
});
