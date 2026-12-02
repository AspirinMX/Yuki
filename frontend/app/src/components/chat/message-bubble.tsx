import * as Haptics from 'expo-haptics';
import { Image } from 'expo-image';
import * as WebBrowser from 'expo-web-browser';
import { memo, useEffect, useRef, useState } from 'react';
import { Platform, StyleSheet, Text, View } from 'react-native';
import ReanimatedSwipeable, {
  type SwipeableMethods,
} from 'react-native-gesture-handler/ReanimatedSwipeable';
import Animated, { FadeInDown } from 'react-native-reanimated';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { AppIcon } from '@/components/ui/app-icon';
import { dotApi } from '@/lib/api/dot';
import { formatClockTime, formatMessagePreview } from '@/lib/formatters/chat';
import type { Message, MessagePart } from '@/lib/types/api';
import { useAppTheme } from '@/theme/theme-provider';
import { concentric, Radii, Typography } from '@/theme/tokens';

const MEDIA_INSET = 4;
const MEDIA_INNER_RADIUS = concentric(Radii.bubble, MEDIA_INSET);
const FILE_CHIP_RADIUS = concentric(Radii.bubble, 10);

const mediaUrlCache = new Map<string, { url: string; thumb?: string }>();

function RemoteImageBubble({
  assetId,
  onPreview,
}: {
  assetId: string;
  onPreview: (url: string) => void;
}) {
  const { palette } = useAppTheme();
  const [urls, setUrls] = useState<{ url: string; thumb?: string } | null>(
    () => mediaUrlCache.get(assetId) ?? null,
  );

  useEffect(() => {
    if (urls) return;
    let active = true;
    dotApi
      .getMediaUrl(assetId)
      .then((res) => {
        if (!active) return;
        const entry = { url: res.url, thumb: res.thumbnail_url || res.url };
        mediaUrlCache.set(assetId, entry);
        setUrls(entry);
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [assetId, urls]);

  if (!urls) {
    return (
      <View style={[styles.imagePlaceholder, { backgroundColor: palette.fillSubtle }]}>
        <AppIcon name="image" size={24} color={palette.textTertiary} />
      </View>
    );
  }

  return (
    <JellyPressable onPress={() => onPreview(urls.url)}>
      <Image
        source={{ uri: urls.thumb ?? urls.url }}
        style={styles.bubbleImage}
        contentFit="cover"
      />
    </JellyPressable>
  );
}

interface WebSourceItem {
  title?: string;
  url?: string;
}

function parseWebSources(part: MessagePart): WebSourceItem[] {
  if (!Array.isArray(part.data)) return [];
  return (part.data as WebSourceItem[]).filter((s) => Boolean(s?.url));
}

interface MessageBubbleProps {
  message: Message;
  assistantName?: string;
  replyToMessage?: Message | null;
  prevSameSender: boolean;
  nextSameSender: boolean;
  onPreviewImage: (url: string) => void;
  onRetry?: (id: string) => void;
  onReply?: (message: Message) => void;
  onOpenActions?: (message: Message) => void;
}

export const MessageBubble = memo(function MessageBubble({
  message,
  assistantName = '助手',
  replyToMessage,
  prevSameSender,
  nextSameSender,
  onPreviewImage,
  onRetry,
  onReply,
  onOpenActions,
}: MessageBubbleProps) {
  const { palette } = useAppTheme();
  const swipeRef = useRef<SwipeableMethods>(null);

  // 对话新话题分割线（绝不暴露后端 Epoch 文本）
  const isBoundary =
    message.role === 'system_event' ||
    message.parts?.some((p) => p.type === 'context_boundary');

  if (isBoundary) {
    return (
      <View style={styles.boundaryRow}>
        <View style={[styles.boundaryLine, { backgroundColor: palette.divider }]} />
        <Text style={[styles.boundaryText, { color: palette.textTertiary }]}>新话题</Text>
        <View style={[styles.boundaryLine, { backgroundColor: palette.divider }]} />
      </View>
    );
  }

  const isMine = message.role === 'user';
  const imageParts = (message.parts ?? []).filter((p) => p.type === 'image' && p.asset_id);
  const fileParts = (message.parts ?? []).filter((p) => p.type === 'file');
  const webSources = (message.parts ?? [])
    .filter((p) => p.type === 'web_sources')
    .flatMap(parseWebSources);

  const textBody = message.content_text?.trim() ?? '';
  const hasImages = imageParts.length > 0;
  const hasTextOrFiles =
    Boolean(textBody) || fileParts.length > 0 || Boolean(replyToMessage) || !nextSameSender;

  const cornerRadii = isMine
    ? {
        borderTopLeftRadius: Radii.bubble,
        borderBottomLeftRadius: Radii.bubble,
        borderTopRightRadius: prevSameSender ? 8 : Radii.bubble,
        borderBottomRightRadius: nextSameSender ? 8 : 6,
      }
    : {
        borderTopRightRadius: Radii.bubble,
        borderBottomRightRadius: Radii.bubble,
        borderTopLeftRadius: prevSameSender ? 8 : Radii.bubble,
        borderBottomLeftRadius: nextSameSender ? 8 : 6,
      };

  const innerContent = (
    <View style={styles.bubbleContent}>
      {imageParts.map((part, idx) => (
        <RemoteImageBubble
          key={`${part.asset_id}-${idx}`}
          assetId={part.asset_id!}
          onPreview={onPreviewImage}
        />
      ))}

      {hasTextOrFiles ? (
        <View style={hasImages ? styles.mediaTextPad : styles.textContent}>
          {replyToMessage ? (
            <View
              style={[
                styles.replyQuoteBox,
                {
                  backgroundColor: isMine
                    ? 'rgba(255,255,255,0.18)'
                    : palette.fillSecondary,
                },
              ]}
            >
              <View
                style={[
                  styles.replyBar,
                  { backgroundColor: isMine ? '#FFFFFF' : palette.accent },
                ]}
              />
              <View style={styles.replyQuoteMeta}>
                <Text
                  numberOfLines={1}
                  style={[
                    styles.replyQuoteAuthor,
                    { color: isMine ? '#FFFFFF' : palette.accent },
                  ]}
                >
                  {replyToMessage.role === 'user' ? '我' : assistantName}
                </Text>
                <Text
                  numberOfLines={1}
                  style={[
                    styles.replyQuoteText,
                    { color: isMine ? 'rgba(255,255,255,0.82)' : palette.textSecondary },
                  ]}
                >
                  {formatMessagePreview(replyToMessage)}
                </Text>
              </View>
            </View>
          ) : null}

          {fileParts.map((part, idx) => (
            <View
              key={`${part.asset_id ?? part.filename}-${idx}`}
              style={[
                styles.fileChip,
                {
                  backgroundColor: isMine ? 'rgba(255,255,255,0.18)' : palette.fillSecondary,
                },
              ]}
            >
              <AppIcon
                name="document"
                size={18}
                color={isMine ? '#FFFFFF' : palette.accent}
              />
              <Text
                numberOfLines={1}
                style={[
                  styles.fileName,
                  { color: isMine ? '#FFFFFF' : palette.text },
                ]}
              >
                {part.filename || '附件文件'}
              </Text>
            </View>
          ))}

          {textBody ? (
            <Text
              style={[
                styles.bodyText,
                { color: isMine ? palette.bubbleMineText : palette.bubblePeerText },
              ]}
            >
              {textBody}
            </Text>
          ) : null}

          {!nextSameSender ? (
            <Text
              style={[
                styles.timeText,
                {
                  color: isMine ? 'rgba(255,255,255,0.74)' : palette.textTertiary,
                },
              ]}
            >
              {message._failed
                ? '发送失败'
                : message._optimistic
                  ? '发送中…'
                  : formatClockTime(message.created_at)}
            </Text>
          ) : null}
        </View>
      ) : null}
    </View>
  );

  const rowContent = (
    <Animated.View
      entering={FadeInDown.springify().damping(14).stiffness(280).mass(0.7)}
      style={[
        styles.row,
        isMine ? styles.rowRight : styles.rowLeft,
        { marginTop: prevSameSender ? 3 : 10 },
      ]}
    >
      <View style={[styles.bubbleCol, isMine ? styles.alignEnd : styles.alignStart]}>
        <View style={styles.bubbleLine}>
          {isMine && message._failed && onRetry ? (
            <JellyPressable compact onPress={() => onRetry(message.id)} style={styles.retryBtn}>
              <AppIcon name="refresh" size={18} color={palette.danger} />
            </JellyPressable>
          ) : null}

          <JellyPressable
            onLongPress={onOpenActions ? () => onOpenActions(message) : undefined}
            haptic="light"
          >
            <View
              style={[
                hasImages ? styles.bubbleBoxMedia : styles.bubbleBox,
                cornerRadii,
                {
                  backgroundColor: isMine ? palette.bubbleMineBg : palette.bubblePeerBg,
                },
              ]}
            >
              {innerContent}
            </View>
          </JellyPressable>
        </View>

        {webSources.length > 0 ? (
          <View style={styles.sourcesWrap}>
            {webSources.slice(0, 4).map((src, idx) => (
              <JellyPressable
                key={`${src.url}-${idx}`}
                onPress={() => {
                  if (src.url) {
                    WebBrowser.openBrowserAsync(src.url).catch(() => undefined);
                  }
                }}
              >
                <View
                  style={[
                    styles.sourceChip,
                    { backgroundColor: palette.cardSurface },
                  ]}
                >
                  <AppIcon name="link" size={12} color={palette.accent} />
                  <Text
                    numberOfLines={1}
                    style={[styles.sourceText, { color: palette.textSecondary }]}
                  >
                    {src.title || src.url}
                  </Text>
                </View>
              </JellyPressable>
            ))}
          </View>
        ) : null}
      </View>
    </Animated.View>
  );

  if (!onReply || message._optimistic) {
    return rowContent;
  }

  // Telegram 风格左滑快速引用回复，触发触觉反馈并自动弹回
  return (
    <ReanimatedSwipeable
      ref={swipeRef}
      friction={2}
      rightThreshold={38}
      overshootRight={false}
      onSwipeableWillOpen={() => {
        if (Platform.OS !== 'web') {
          Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Light).catch(() => undefined);
        }
        onReply(message);
        swipeRef.current?.close();
      }}
      renderRightActions={() => (
        <View style={styles.swipeReplyHint}>
          <View style={[styles.swipeReplyCircle, { backgroundColor: palette.accentSoft }]}>
            <AppIcon name="reply" size={16} color={palette.accent} />
          </View>
        </View>
      )}
    >
      {rowContent}
    </ReanimatedSwipeable>
  );
});

const styles = StyleSheet.create({
  row: {
    width: '100%',
    paddingHorizontal: 14,
  },
  rowRight: {
    alignItems: 'flex-end',
  },
  rowLeft: {
    alignItems: 'flex-start',
  },
  bubbleCol: {
    maxWidth: '82%',
    gap: 6,
  },
  alignEnd: {
    alignItems: 'flex-end',
  },
  alignStart: {
    alignItems: 'flex-start',
  },
  bubbleLine: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
  },
  retryBtn: {
    padding: 4,
  },
  bubbleBox: {
    paddingHorizontal: 12,
    paddingVertical: 10,
  },
  bubbleBoxMedia: {
    padding: MEDIA_INSET,
  },
  bubbleContent: {
    gap: 6,
  },
  textContent: {
    gap: 6,
  },
  mediaTextPad: {
    gap: 6,
    paddingHorizontal: 8,
    paddingVertical: 6,
  },
  replyQuoteBox: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    paddingHorizontal: 8,
    paddingVertical: 6,
    borderRadius: FILE_CHIP_RADIUS,
  },
  replyBar: {
    width: 2.5,
    height: 28,
    borderRadius: 2,
  },
  replyQuoteMeta: {
    flex: 1,
    gap: 1,
  },
  replyQuoteAuthor: {
    fontSize: 11.5,
    fontWeight: '700',
  },
  replyQuoteText: {
    fontSize: 12,
  },
  bodyText: {
    fontSize: 15.5,
    lineHeight: 22,
  },
  timeText: {
    fontSize: 10.5,
    alignSelf: 'flex-end',
    marginTop: 1,
    ...Typography.tabular,
  },
  bubbleImage: {
    width: 220,
    height: 170,
    borderRadius: MEDIA_INNER_RADIUS,
  },
  imagePlaceholder: {
    width: 220,
    height: 170,
    borderRadius: MEDIA_INNER_RADIUS,
    alignItems: 'center',
    justifyContent: 'center',
  },
  fileChip: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    paddingHorizontal: 10,
    paddingVertical: 8,
    borderRadius: FILE_CHIP_RADIUS,
  },
  fileName: {
    fontSize: 13,
    fontWeight: '600',
    maxWidth: 180,
  },
  sourcesWrap: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    gap: 6,
    marginTop: 2,
  },
  sourceChip: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 4,
    paddingHorizontal: 10,
    paddingVertical: 5,
    borderRadius: Radii.pill,
    maxWidth: 200,
  },
  sourceText: {
    fontSize: 12,
    flexShrink: 1,
  },
  swipeReplyHint: {
    width: 56,
    alignItems: 'center',
    justifyContent: 'center',
  },
  swipeReplyCircle: {
    width: 34,
    height: 34,
    borderRadius: 17,
    alignItems: 'center',
    justifyContent: 'center',
  },
  boundaryRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    paddingHorizontal: 28,
    marginVertical: 16,
  },
  boundaryLine: {
    flex: 1,
    height: 1,
  },
  boundaryText: {
    fontSize: 12,
    fontWeight: '600',
  },
});
