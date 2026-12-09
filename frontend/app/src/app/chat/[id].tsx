import * as Clipboard from 'expo-clipboard';
import { Image } from 'expo-image';
import { useLocalSearchParams, useRouter } from 'expo-router';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ActivityIndicator,
  FlatList,
  Modal,
  Pressable,
  StyleSheet,
  View,
  type NativeScrollEvent,
  type NativeSyntheticEvent,
} from 'react-native';
import Animated, { FadeIn, FadeOut, useAnimatedStyle } from 'react-native-reanimated';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { GlassComposer } from '@/components/chat/glass-composer';
import { MessageBubble } from '@/components/chat/message-bubble';
import { GlassModal } from '@/components/glass/glass-modal';
import { GlassStage } from '@/components/glass/glass-stage';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { LiveIsland } from '@/components/glass/live-island';
import { AppIcon } from '@/components/ui/app-icon';
import { AppText as Text } from '@/components/ui/app-text';
import { AvatarBadge } from '@/components/ui/avatar-badge';
import { useIme } from '@/components/ui/ime-provider';
import { ApiError } from '@/lib/api/client';
import { yukiApi } from '@/lib/api/yuki';
import {
  formatAssistantLiveStatus,
  formatChatTimestamp,
  shouldShowChatTimestamp,
} from '@/lib/formatters/chat';
import { hapticSuccess } from '@/lib/haptics';
import type { Assistant, Message, MessagePart } from '@/lib/types/api';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii } from '@/theme/tokens';
import { useAppTranslation } from '@/lib/i18n/provider';

const QUICK_STARTERS = [
  'chat.suggestIntro',
  'chat.suggestNews',
  'chat.suggestReminder',
] as const;

export default function ChatScreen() {
  const { t, locale } = useAppTranslation();
  const { id } = useLocalSearchParams<{ id: string }>();
  const assistantId = Array.isArray(id) ? id[0] : id;
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const { palette } = useAppTheme();
  const { height: keyboardHeight } = useIme();
  const restBottom = Math.max(insets.bottom, 10);

  const dockImeStyle = useAnimatedStyle(() => ({
    bottom: Math.max(0, keyboardHeight.get() - restBottom),
  }));

  const contentImeStyle = useAnimatedStyle(() => ({
    paddingBottom: Math.max(0, keyboardHeight.get() - restBottom),
  }));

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
  const [replyTarget, setReplyTarget] = useState<Message | null>(null);
  const [actionTarget, setActionTarget] = useState<Message | null>(null);
  const [showScrollBottom, setShowScrollBottom] = useState(false);

  const listRef = useRef<FlatList<Message>>(null);
  const toastTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const hasAssistantInStoreRef = useRef(false);

  const showToast = useCallback((msg: string) => {
    setToastText(msg);
    if (toastTimer.current) clearTimeout(toastTimer.current);
    toastTimer.current = setTimeout(() => setToastText(null), 2200);
  }, []);

  const assistant = useMemo(
    () => assistants.find((a) => a.id === assistantId) ?? fallbackAssistant,
    [assistants, assistantId, fallbackAssistant],
  );

  useEffect(() => {
    hasAssistantInStoreRef.current = assistants.some((a) => a.id === assistantId);
  }, [assistants, assistantId]);

  const messages = useMemo(
    () => (assistantId ? (messagesByAssistant[assistantId] ?? []) : []),
    [assistantId, messagesByAssistant],
  );

  const messageBySeq = useMemo(() => {
    const map = new Map<number, Message>();
    for (const msg of messages) {
      if (msg.seq > 0) {
        map.set(Math.floor(msg.seq), msg);
      }
    }
    return map;
  }, [messages]);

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

    const ensureAssistant = hasAssistantInStoreRef.current
      ? Promise.resolve()
      : yukiApi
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
  }, [assistantId, loadMessages, markRead, upsertAssistantLocal]);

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

  const handleSend = async (text: string, parts: MessagePart[], replyToSeq?: number) => {
    if (!assistantId) return;
    try {
      await sendMessage(assistantId, text, parts, replyToSeq);
    } catch (err) {
      showToast(err instanceof ApiError ? err.message : t('chat.sendFailedTip'));
    }
  };

  const handleStop = async () => {
    if (!assistantId) return;
    setStopping(true);
    try {
      await cancelActiveRun(assistantId);
    } catch {
      showToast(t('chat.stopFailed'));
    } finally {
      setStopping(false);
    }
  };

  const handleCopyMessage = async (msg: Message) => {
    setActionTarget(null);
    const body = msg.content_text?.trim();
    if (!body) return;
    await Clipboard.setStringAsync(body);
    hapticSuccess();
    showToast(t('chat.copiedText'));
  };

  const handleScroll = useCallback((e: NativeSyntheticEvent<NativeScrollEvent>) => {
    const offsetY = e.nativeEvent.contentOffset.y;
    setShowScrollBottom((prev) => {
      if (!prev && offsetY > 240) return true;
      if (prev && offsetY < 140) return false;
      return prev;
    });
  }, []);

  const scrollToLatest = () => {
    listRef.current?.scrollToOffset({ offset: 0, animated: true });
    setShowScrollBottom(false);
  };

  const activeRun = assistantId ? activeRuns[assistantId] : undefined;
  const liveLabel = formatAssistantLiveStatus(assistant?.status, activeRun?.toolName, t);
  const islandVisible = Boolean(liveLabel) || wsState === 'reconnecting';
  const islandText = liveLabel || t('chat.reconnecting');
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
                name={assistant?.name ?? t('chat.assistant')}
                seed={assistantId}
                size={32}
                online={Boolean(liveLabel)}
                dotColor={palette.accent}
              />
              <View style={styles.titleMeta}>
                <Text numberOfLines={1} style={[styles.navName, { color: palette.text }]}>
                  {assistant?.name ?? t('chat.conversation')}
                </Text>
                <Text
                  numberOfLines={1}
                  style={[
                    styles.navSub,
                    { color: liveLabel ? palette.accent : palette.textSecondary },
                  ]}
                >
                  {liveLabel || t('chat.online')}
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

      {/* 底部悬浮回底按钮 + 液态玻璃输入岛（120fps 紧贴 IME 上缘） */}
      <Animated.View pointerEvents="box-none" style={[styles.bottomDock, dockImeStyle]}>
        {showScrollBottom ? (
          <Animated.View
            entering={FadeIn.duration(160)}
            exiting={FadeOut.duration(140)}
            style={styles.scrollBottomWrap}
            pointerEvents="box-none"
          >
            <JellyPressable compact onPress={scrollToLatest}>
              <LiquidGlassSurface
                variant="island"
                radius={Radii.pill}
                floating
                contentStyle={styles.scrollBottomCircle}
              >
                <AppIcon name="chevron-down" size={20} color={palette.text} />
              </LiquidGlassSurface>
            </JellyPressable>
          </Animated.View>
        ) : null}

        <GlassComposer
          bottomInset={insets.bottom}
          replyTarget={replyTarget}
          replySenderName={assistant?.name}
          onCancelReply={() => setReplyTarget(null)}
          onSend={handleSend}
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
      </Animated.View>
    </View>
  );

  return (
    <GlassStage overlay={overlay}>
      <Animated.View style={[styles.flex, contentImeStyle]}>
        {loadingInitial && messages.length === 0 ? (
          <View style={styles.centerLoading}>
            <ActivityIndicator size="small" color={palette.accent} />
          </View>
        ) : messages.length === 0 ? (
          <View
            style={[
              styles.welcomeWrap,
              { paddingTop: topHeaderHeight + 24, paddingBottom: insets.bottom + 110 },
            ]}
          >
            <AvatarBadge name={assistant?.name ?? t('chat.assistant')} seed={assistantId} size={74} />
            <Text style={[styles.welcomeName, { color: palette.text }]}>
              {assistant?.name ?? t('chat.newConversation')}
            </Text>
            {assistant?.bio ? (
              <Text style={[styles.welcomeBio, { color: palette.textSecondary }]}>
                {assistant.bio}
              </Text>
            ) : null}

            <View style={styles.starterCol}>
              {QUICK_STARTERS.map((starter) => (
                <JellyPressable
                  key={starter}
                  onPress={() => {
                    const text = t(starter);
                    void handleSend(text, [{ type: 'text', text }]);
                  }}
                  style={styles.starterFull}
                >
                  <View style={[styles.starterPill, { backgroundColor: palette.cardSurface }]}>
                    <Text style={[styles.starterText, { color: palette.text }]}>{t(starter)}</Text>
                    <AppIcon name="send" size={14} color={palette.accent} />
                  </View>
                </JellyPressable>
              ))}
            </View>
          </View>
        ) : (
          <FlatList
            ref={listRef}
            data={invertedMessages}
            inverted
            keyExtractor={(item) => item.id}
            keyboardDismissMode="interactive"
            keyboardShouldPersistTaps="handled"
            onScroll={handleScroll}
            scrollEventThrottle={16}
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
              const quoted = item.reply_to_seq
                ? (messageBySeq.get(Math.floor(item.reply_to_seq)) ?? null)
                : null;
              const timestampLabel =
                item.role !== 'system_event' &&
                shouldShowChatTimestamp(item.created_at, earlier?.created_at)
                  ? formatChatTimestamp(item.created_at, t, locale)
                  : undefined;

              return (
                <MessageBubble
                  message={item}
                  assistantName={assistant?.name}
                  replyToMessage={quoted}
                  prevSameSender={prevSameSender}
                  nextSameSender={nextSameSender}
                  timestampLabel={timestampLabel}
                  onPreviewImage={(url) => setPreviewUrl(url)}
                  onRetry={
                    assistantId ? (optId) => void retryMessage(assistantId, optId) : undefined
                  }
                  onOpenActions={(msg) => setActionTarget(msg)}
                  onNotify={showToast}
                />
              );
            }}
          />
        )}
      </Animated.View>

      {/* 长按消息快捷操作菜单 */}
      <GlassModal
        visible={actionTarget !== null}
        onClose={() => setActionTarget(null)}
        position="bottom"
      >
        {actionTarget ? (
          <View style={styles.sheetList}>
            {!actionTarget._optimistic ? (
              <JellyPressable
                onPress={() => {
                  const target = actionTarget;
                  setActionTarget(null);
                  setReplyTarget(target);
                }}
              >
                <View style={styles.sheetRow}>
                  <AppIcon name="reply" size={19} color={palette.accent} />
                  <Text style={[styles.sheetRowText, { color: palette.text }]}>{t('chat.reply')}</Text>
                </View>
              </JellyPressable>
            ) : null}

            {actionTarget.content_text?.trim() ? (
              <JellyPressable onPress={() => void handleCopyMessage(actionTarget)}>
                <View style={styles.sheetRow}>
                  <AppIcon name="copy" size={19} color={palette.text} />
                  <Text style={[styles.sheetRowText, { color: palette.text }]}>{t('chat.copyText')}</Text>
                </View>
              </JellyPressable>
            ) : null}

            {actionTarget._failed && assistantId ? (
              <JellyPressable
                onPress={() => {
                  const optId = actionTarget.id;
                  setActionTarget(null);
                  void retryMessage(assistantId, optId);
                }}
              >
                <View style={styles.sheetRow}>
                  <AppIcon name="refresh" size={19} color={palette.danger} />
                  <Text style={[styles.sheetRowText, { color: palette.danger }]}>{t('chat.resend')}</Text>
                </View>
              </JellyPressable>
            ) : null}
          </View>
        ) : null}
      </GlassModal>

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
  welcomeWrap: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: 24,
    gap: 10,
  },
  welcomeName: {
    fontSize: 22,
    fontWeight: '700',
    marginTop: 4,
  },
  welcomeBio: {
    fontSize: 14,
    textAlign: 'center',
    lineHeight: 20,
    marginBottom: 8,
  },
  starterCol: {
    width: '100%',
    gap: 10,
    marginTop: 8,
  },
  starterFull: {
    width: '100%',
  },
  starterPill: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 10,
    paddingHorizontal: 16,
    paddingVertical: 14,
    borderRadius: 18,
  },
  starterText: {
    flex: 1,
    fontSize: 14.5,
    fontWeight: '500',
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
    paddingLeft: 6,
    paddingRight: 14,
    paddingVertical: 6,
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
  scrollBottomWrap: {
    alignItems: 'flex-end',
    paddingRight: 16,
    marginBottom: 8,
  },
  scrollBottomCircle: {
    width: 40,
    height: 40,
    alignItems: 'center',
    justifyContent: 'center',
  },
  sheetList: {
    paddingVertical: 2,
    gap: 2,
  },
  sheetRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    paddingHorizontal: 4,
    height: 48,
  },
  sheetRowText: {
    fontSize: 15.5,
    fontWeight: '500',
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
