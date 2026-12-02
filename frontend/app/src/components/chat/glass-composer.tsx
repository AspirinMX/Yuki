import * as DocumentPicker from 'expo-document-picker';
import { Image } from 'expo-image';
import * as ImagePicker from 'expo-image-picker';
import { LinearGradient } from 'expo-linear-gradient';
import { useState } from 'react';
import {
  ActivityIndicator,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import Animated, { FadeInDown, FadeOutDown } from 'react-native-reanimated';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { AppIcon } from '@/components/ui/app-icon';
import { dotApi } from '@/lib/api/dot';
import type { MessagePart } from '@/lib/types/api';
import { useAppTheme } from '@/theme/theme-provider';

export interface PendingAttachment {
  assetId: string;
  type: 'image' | 'file';
  filename: string;
  mimeType: string;
  localUri?: string;
}

interface GlassComposerProps {
  bottomInset: number;
  onSend: (text: string, parts: MessagePart[]) => Promise<void>;
  onNewTopic: () => void;
  onOpenSchedules: () => void;
  onError?: (msg: string) => void;
}

export function GlassComposer({
  bottomInset,
  onSend,
  onNewTopic,
  onOpenSchedules,
  onError,
}: GlassComposerProps) {
  const { palette } = useAppTheme();
  const [text, setText] = useState('');
  const [attachments, setAttachments] = useState<PendingAttachment[]>([]);
  const [menuOpen, setMenuOpen] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [sending, setSending] = useState(false);

  const canSend = (text.trim().length > 0 || attachments.length > 0) && !uploading && !sending;

  const uploadFile = async (
    uri: string,
    name: string,
    mimeType: string,
    kind: 'image' | 'file',
  ) => {
    setUploading(true);
    try {
      const asset = await dotApi.uploadMediaDirect({ uri, name, mimeType });
      setAttachments((prev) => [
        ...prev,
        {
          assetId: asset.id,
          type: kind,
          filename: asset.filename || name,
          mimeType: asset.mime_type || mimeType,
          localUri: kind === 'image' ? uri : undefined,
        },
      ]);
    } catch {
      onError?.('附件上传失败，请稍后重试');
    } finally {
      setUploading(false);
    }
  };

  const handlePickImage = async (fromCamera: boolean) => {
    setMenuOpen(false);
    try {
      if (fromCamera) {
        const perm = await ImagePicker.requestCameraPermissionsAsync();
        if (!perm.granted) {
          onError?.('需要相机权限才能拍照');
          return;
        }
        const res = await ImagePicker.launchCameraAsync({ quality: 0.85 });
        if (res.canceled || !res.assets?.[0]) return;
        const asset = res.assets[0];
        await uploadFile(
          asset.uri,
          asset.fileName || `photo-${Date.now()}.jpg`,
          asset.mimeType || 'image/jpeg',
          'image',
        );
      } else {
        const res = await ImagePicker.launchImageLibraryAsync({
          mediaTypes: ['images'],
          quality: 0.85,
        });
        if (res.canceled || !res.assets?.[0]) return;
        const asset = res.assets[0];
        await uploadFile(
          asset.uri,
          asset.fileName || `image-${Date.now()}.jpg`,
          asset.mimeType || 'image/jpeg',
          'image',
        );
      }
    } catch {
      onError?.('选择图片失败');
    }
  };

  const handlePickDocument = async () => {
    setMenuOpen(false);
    try {
      const res = await DocumentPicker.getDocumentAsync({ copyToCacheDirectory: true });
      if (res.canceled || !res.assets?.[0]) return;
      const doc = res.assets[0];
      await uploadFile(
        doc.uri,
        doc.name || `file-${Date.now()}`,
        doc.mimeType || 'application/octet-stream',
        'file',
      );
    } catch {
      onError?.('选择文件失败');
    }
  };

  const handleSubmit = async () => {
    if (!canSend) return;
    const content = text.trim();
    const parts: MessagePart[] = [];
    if (content) {
      parts.push({ type: 'text', text: content });
    }
    for (const att of attachments) {
      parts.push({
        type: att.type,
        asset_id: att.assetId,
        filename: att.filename,
        mime_type: att.mimeType,
      });
    }

    setText('');
    setAttachments([]);
    setMenuOpen(false);
    setSending(true);
    try {
      await onSend(content, parts);
    } finally {
      setSending(false);
    }
  };

  return (
    <View style={[styles.wrapper, { paddingBottom: Math.max(bottomInset, 10) + 6 }]}>
      {menuOpen ? (
        <Animated.View
          entering={FadeInDown.springify().damping(16).stiffness(280)}
          exiting={FadeOutDown.duration(140)}
          style={styles.trayWrap}
        >
          <LiquidGlassSurface
            variant="island"
            radius={24}
            floating
            contentStyle={styles.trayGrid}
          >
            <JellyPressable onPress={() => void handlePickImage(false)} style={styles.trayItem}>
              <View style={[styles.trayIcon, { backgroundColor: palette.accentSoft }]}>
                <AppIcon name="image" size={20} color={palette.accent} />
              </View>
              <Text style={[styles.trayLabel, { color: palette.text }]}>相册</Text>
            </JellyPressable>

            <JellyPressable onPress={() => void handlePickImage(true)} style={styles.trayItem}>
              <View style={[styles.trayIcon, { backgroundColor: palette.successSoft }]}>
                <AppIcon name="camera" size={20} color={palette.success} />
              </View>
              <Text style={[styles.trayLabel, { color: palette.text }]}>拍照</Text>
            </JellyPressable>

            <JellyPressable onPress={() => void handlePickDocument()} style={styles.trayItem}>
              <View style={[styles.trayIcon, { backgroundColor: palette.purpleSoft }]}>
                <AppIcon name="document" size={20} color={palette.purple} />
              </View>
              <Text style={[styles.trayLabel, { color: palette.text }]}>文件</Text>
            </JellyPressable>

            <JellyPressable
              onPress={() => {
                setMenuOpen(false);
                onOpenSchedules();
              }}
              style={styles.trayItem}
            >
              <View style={[styles.trayIcon, { backgroundColor: palette.warningSoft }]}>
                <AppIcon name="clock" size={20} color={palette.warning} />
              </View>
              <Text style={[styles.trayLabel, { color: palette.text }]}>定提醒</Text>
            </JellyPressable>

            <JellyPressable
              onPress={() => {
                setMenuOpen(false);
                onNewTopic();
              }}
              style={styles.trayItem}
            >
              <View style={[styles.trayIcon, { backgroundColor: palette.divider }]}>
                <AppIcon name="sparkles" size={20} color={palette.text} />
              </View>
              <Text style={[styles.trayLabel, { color: palette.text }]}>新话题</Text>
            </JellyPressable>
          </LiquidGlassSurface>
        </Animated.View>
      ) : null}

      {attachments.length > 0 ? (
        <ScrollView
          horizontal
          showsHorizontalScrollIndicator={false}
          contentContainerStyle={styles.attachBar}
        >
          {attachments.map((att) => (
            <LiquidGlassSurface
              key={att.assetId}
              variant="chip"
              radius={16}
              floating
              contentStyle={styles.attachChip}
            >
              {att.localUri ? (
                <Image source={{ uri: att.localUri }} style={styles.attachThumb} contentFit="cover" />
              ) : (
                <AppIcon name="document" size={16} color={palette.accent} />
              )}
              <Text numberOfLines={1} style={[styles.attachName, { color: palette.text }]}>
                {att.filename}
              </Text>
              <JellyPressable
                compact
                onPress={() =>
                  setAttachments((prev) => prev.filter((item) => item.assetId !== att.assetId))
                }
              >
                <AppIcon name="close" size={15} color={palette.textSecondary} />
              </JellyPressable>
            </LiquidGlassSurface>
          ))}
        </ScrollView>
      ) : null}

      <LiquidGlassSurface
        variant="island"
        radius={28}
        floating
        interactive
        contentStyle={styles.composerRow}
      >
        <JellyPressable
          compact
          onPress={() => setMenuOpen((prev) => !prev)}
          style={styles.leftBtn}
        >
          <View
            style={[
              styles.iconCircle,
              {
                backgroundColor: menuOpen ? palette.accentSoft : palette.divider,
              },
            ]}
          >
            {uploading ? (
              <ActivityIndicator size="small" color={palette.accent} />
            ) : (
              <AppIcon
                name={menuOpen ? 'close' : 'plus'}
                size={20}
                color={menuOpen ? palette.accent : palette.textSecondary}
              />
            )}
          </View>
        </JellyPressable>

        <TextInput
          placeholder="发消息…"
          placeholderTextColor={palette.textTertiary}
          multiline
          value={text}
          onChangeText={setText}
          style={[styles.input, { color: palette.text }]}
        />

        <JellyPressable
          compact
          disabled={!canSend}
          onPress={() => void handleSubmit()}
          haptic="medium"
        >
          <LinearGradient
            colors={
              canSend
                ? [palette.accentGradient[0], palette.accentGradient[1]]
                : [palette.divider, palette.divider]
            }
            style={styles.sendCircle}
          >
            <AppIcon
              name="send"
              size={18}
              color={canSend ? '#FFFFFF' : palette.textTertiary}
            />
          </LinearGradient>
        </JellyPressable>
      </LiquidGlassSurface>
    </View>
  );
}

const styles = StyleSheet.create({
  wrapper: {
    paddingHorizontal: 14,
    gap: 8,
  },
  trayWrap: {
    width: '100%',
  },
  trayGrid: {
    flexDirection: 'row',
    justifyContent: 'space-around',
    paddingVertical: 14,
    paddingHorizontal: 8,
  },
  trayItem: {
    alignItems: 'center',
    gap: 6,
    width: 60,
  },
  trayIcon: {
    width: 44,
    height: 44,
    borderRadius: 15,
    alignItems: 'center',
    justifyContent: 'center',
  },
  trayLabel: {
    fontSize: 11.5,
    fontWeight: '600',
  },
  attachBar: {
    gap: 8,
    paddingHorizontal: 2,
  },
  attachChip: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    paddingHorizontal: 10,
    paddingVertical: 6,
  },
  attachThumb: {
    width: 24,
    height: 24,
    borderRadius: 6,
  },
  attachName: {
    fontSize: 12,
    maxWidth: 110,
  },
  composerRow: {
    flexDirection: 'row',
    alignItems: 'flex-end',
    paddingHorizontal: 8,
    paddingVertical: 6,
    gap: 8,
  },
  leftBtn: {
    marginBottom: 1,
  },
  iconCircle: {
    width: 36,
    height: 36,
    borderRadius: 18,
    alignItems: 'center',
    justifyContent: 'center',
  },
  input: {
    flex: 1,
    fontSize: 15.5,
    lineHeight: 21,
    maxHeight: 120,
    paddingTop: 7,
    paddingBottom: 7,
  },
  sendCircle: {
    width: 36,
    height: 36,
    borderRadius: 18,
    alignItems: 'center',
    justifyContent: 'center',
    marginBottom: 1,
  },
});
