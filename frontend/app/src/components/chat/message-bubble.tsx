import { Image } from 'expo-image';
import * as WebBrowser from 'expo-web-browser';
import { memo, useEffect, useState } from 'react';
import { StyleSheet, View } from 'react-native';
import Animated, { FadeInDown } from 'react-native-reanimated';
import { MarkdownText, PlainLinkText } from '@/components/chat/markdown-text';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { AppIcon } from '@/components/ui/app-icon';
import { AppText as Text } from '@/components/ui/app-text';
import { yukiApi } from '@/lib/api/yuki';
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
    yukiApi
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
  onOpenActions?: (message: Message) => void;
  onNotify?: (msg: string) => void;
}

export const MessageBubble = memo(function MessageBubble({
  message,
  assistantName = '助手',
  replyToMessage,
  prevSameSender,
  nextSameSender,
  onPreviewImage,
  onRetry,
  onOpenActions,
  onNotify,
}: MessageBubbleProps) {
  const { palette } = useAppTheme();

  // 无限单流聊天：静默隐藏历史上下文边界项，仅展示真实系统提示文本
  if (message.parts?.some((p) => p.type === 'context_boundary')) {
    return null;
  }

  if (message.role === 'system_event') {
    const notice = message.content_text?.trim();
    if (!notice) return null;
    return (
      <View style={styles.boundaryRow}>
        <Text style={[styles.boundaryText, { color: palette.textTertiary }]}>{notice}</Text>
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
            isMine ? (
              <PlainLinkText
                text={textBody}
                textColor={palette.bubbleMineText}
                linkColor="#FFFFFF"
              />
            ) : (
              <MarkdownText
                text={textBody}
                textColor={palette.bubblePeerText}
                onCopyCode={onNotify ? () => onNotify('已复制代码') : undefined}
              />
            )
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

  return (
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
  boundaryRow: {
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: 28,
    marginVertical: 14,
  },
  boundaryText: {
    fontSize: 12,
    fontWeight: '500',
    textAlign: 'center',
  },
});
