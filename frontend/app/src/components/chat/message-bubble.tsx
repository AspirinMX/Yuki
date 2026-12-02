import * as Clipboard from 'expo-clipboard';
import * as Haptics from 'expo-haptics';
import { Image } from 'expo-image';
import * as WebBrowser from 'expo-web-browser';
import { memo, useEffect, useState } from 'react';
import { Platform, StyleSheet, Text, View } from 'react-native';
import Animated, { FadeInDown } from 'react-native-reanimated';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { AppIcon } from '@/components/ui/app-icon';
import { dotApi } from '@/lib/api/dot';
import { formatClockTime } from '@/lib/formatters/chat';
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
  prevSameSender: boolean;
  nextSameSender: boolean;
  onPreviewImage: (url: string) => void;
  onRetry?: (id: string) => void;
  onCopied?: () => void;
}

export const MessageBubble = memo(function MessageBubble({
  message,
  prevSameSender,
  nextSameSender,
  onPreviewImage,
  onRetry,
  onCopied,
}: MessageBubbleProps) {
  const { palette } = useAppTheme();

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
  const hasTextOrFiles = Boolean(textBody) || fileParts.length > 0 || !nextSameSender;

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

  const handleCopy = async () => {
    if (!textBody) return;
    await Clipboard.setStringAsync(textBody);
    if (Platform.OS !== 'web') {
      Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success).catch(() => undefined);
    }
    onCopied?.();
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

          <JellyPressable onLongPress={() => void handleCopy()} haptic="light">
            <View
              style={[
                hasImages ? styles.bubbleBoxMedia : styles.bubbleBox,
                cornerRadii,
                isMine
                  ? { backgroundColor: palette.bubbleMineBg }
                  : {
                      backgroundColor: palette.bubblePeerBg,
                      borderWidth: StyleSheet.hairlineWidth,
                      borderColor: palette.bubblePeerBorder,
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
                    {
                      backgroundColor: palette.cardSurface,
                      borderColor: palette.cardBorder,
                    },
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
    borderWidth: StyleSheet.hairlineWidth,
    maxWidth: 200,
  },
  sourceText: {
    fontSize: 12,
    flexShrink: 1,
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
