import { useRouter } from 'expo-router';
import { useState } from 'react';
import { ActivityIndicator, Keyboard, ScrollView, StyleSheet, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { BentoCard } from '@/components/glass/bento-card';
import { GlassConfirmModal } from '@/components/glass/glass-modal';
import { GlassStage } from '@/components/glass/glass-stage';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { AppIcon } from '@/components/ui/app-icon';
import { AppText as Text } from '@/components/ui/app-text';
import { GroupedInputRow } from '@/components/ui/glass-input';
import { ImeAwareView } from '@/components/ui/ime-provider';
import {
  DEFAULT_API_BASE_URL,
  getApiBaseUrl,
  getDefaultApiBaseUrl,
  normalizeApiBaseUrl,
  saveCustomApiBaseUrl,
  testApiConnection,
} from '@/lib/api/client';
import { hapticReject, hapticSuccess } from '@/lib/haptics';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii } from '@/theme/tokens';

type TestStatus =
  | { kind: 'idle' }
  | { kind: 'testing' }
  | { kind: 'ok'; message: string }
  | { kind: 'error'; message: string };

type ServerAction = 'test' | 'save';

export default function ServerConfigScreen() {
  const { palette } = useAppTheme();
  const router = useRouter();
  const insets = useSafeAreaInsets();

  const defaultUrl = getDefaultApiBaseUrl();
  const [urlInput, setUrlInput] = useState(() => getApiBaseUrl());
  const [status, setStatus] = useState<TestStatus>({ kind: 'idle' });
  const [saving, setSaving] = useState(false);
  const [confirmedHttpUrl, setConfirmedHttpUrl] = useState<string | null>(null);
  const [pendingHttp, setPendingHttp] = useState<{ action: ServerAction; url: string } | null>(null);

  const isCustomOrModified = urlInput.trim().replace(/\/+$/, '') !== defaultUrl;

  const testConnection = async (url: string) => {
    setStatus({ kind: 'testing' });
    const result = await testApiConnection(url);
    if (result.ok) {
      hapticSuccess();
      setUrlInput(result.url);
      setStatus({ kind: 'ok', message: `连接正常 · ${result.latencyMs} ms` });
    } else {
      hapticReject();
      setStatus({ kind: 'error', message: result.error });
    }
  };

  const saveAddress = async (url: string) => {
    setSaving(true);
    try {
      await saveCustomApiBaseUrl(url);
      hapticSuccess();
      router.back();
    } catch (err) {
      hapticReject();
      setStatus({
        kind: 'error',
        message: err instanceof Error ? err.message : '保存失败，请重试',
      });
    } finally {
      setSaving(false);
    }
  };

  const runAction = (action: ServerAction, url: string) => {
    return action === 'save' ? saveAddress(url) : testConnection(url);
  };

  const requestAction = (action: ServerAction) => {
    if (saving || status.kind === 'testing' || pendingHttp) {
      return;
    }
    const normalized = normalizeApiBaseUrl(urlInput);
    if (!normalized.ok) {
      hapticReject();
      setStatus({ kind: 'error', message: normalized.error });
      return;
    }
    if (normalized.url.startsWith('http://') && normalized.url !== confirmedHttpUrl) {
      Keyboard.dismiss();
      setPendingHttp({ action, url: normalized.url });
      return;
    }
    void runAction(action, normalized.url);
  };

  const confirmHttp = () => {
    if (pendingHttp) {
      setConfirmedHttpUrl(pendingHttp.url);
      setPendingHttp(null);
      void runAction(pendingHttp.action, pendingHttp.url);
    }
  };

  const handleResetDefault = async () => {
    setSaving(true);
    try {
      const next = await saveCustomApiBaseUrl(null);
      setUrlInput(next);
      setConfirmedHttpUrl(null);
      hapticSuccess();
      setStatus({ kind: 'ok', message: '已恢复默认服务器地址' });
    } finally {
      setSaving(false);
    }
  };

  const topOverlay = (
    <View style={[styles.topBar, { paddingTop: insets.top + 8 }]} pointerEvents="box-none">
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

      <LiquidGlassSurface
        variant="island"
        radius={Radii.pill}
        floating
        contentStyle={styles.titlePill}
      >
        <Text style={[styles.navTitle, { color: palette.text }]}>服务器地址</Text>
      </LiquidGlassSurface>

      <View style={styles.navPlaceholder} />
    </View>
  );

  return (
    <GlassStage overlay={topOverlay}>
      <ImeAwareView style={styles.flex}>
        <ScrollView
          keyboardShouldPersistTaps="handled"
          contentContainerStyle={[
            styles.scrollContent,
            {
              paddingTop: insets.top + 76,
              paddingBottom: Math.max(insets.bottom, 20) + 24,
            },
          ]}
        >
          <View style={styles.container}>
            <BentoCard padding={0} radius={Radii.card}>
              <GroupedInputRow
                label="地址"
                icon="globe"
                placeholder={DEFAULT_API_BASE_URL}
                keyboardType="url"
                autoCapitalize="none"
                autoCorrect={false}
                value={urlInput}
                onChangeText={(text) => {
                  setUrlInput(text);
                  setConfirmedHttpUrl(null);
                  if (status.kind !== 'idle') {
                    setStatus({ kind: 'idle' });
                  }
                }}
                onSubmitEditing={() => requestAction('save')}
                isLast
              />
            </BentoCard>

            <View style={styles.hintRow}>
              <Text style={[styles.hintText, { color: palette.textTertiary }]}>
                默认：{defaultUrl}
              </Text>
            </View>

            {status.kind === 'ok' ? (
              <View style={styles.statusRow}>
                <AppIcon name="check" size={16} color={palette.success} />
                <Text style={[styles.statusText, { color: palette.success }]}>
                  {status.message}
                </Text>
              </View>
            ) : null}

            {status.kind === 'error' ? (
              <Text style={[styles.errorText, { color: palette.danger }]}>{status.message}</Text>
            ) : null}

            <View style={styles.actions}>
              <JellyPressable
                onPress={() => requestAction('save')}
                disabled={saving || status.kind === 'testing'}
                haptic="medium"
              >
                <View style={[styles.primaryBtn, { backgroundColor: palette.accent }]}>
                  <Text style={styles.primaryBtnText}>{saving ? '保存中…' : '保存'}</Text>
                </View>
              </JellyPressable>

              <JellyPressable
                onPress={() => requestAction('test')}
                disabled={saving || status.kind === 'testing'}
                haptic="light"
              >
                <View style={[styles.secondaryBtn, { backgroundColor: palette.cardSurface }]}>
                  {status.kind === 'testing' ? (
                    <ActivityIndicator size="small" color={palette.accent} />
                  ) : (
                    <AppIcon name="refresh" size={17} color={palette.accent} />
                  )}
                  <Text style={[styles.secondaryBtnText, { color: palette.accent }]}>
                    {status.kind === 'testing' ? '正在测试连接…' : '测试连接'}
                  </Text>
                </View>
              </JellyPressable>

              {isCustomOrModified ? (
                <JellyPressable
                  onPress={() => void handleResetDefault()}
                  disabled={saving || status.kind === 'testing'}
                  style={styles.resetBtn}
                >
                  <Text style={[styles.resetBtnText, { color: palette.textSecondary }]}>
                    恢复默认地址
                  </Text>
                </JellyPressable>
              ) : null}
            </View>
          </View>
        </ScrollView>
      </ImeAwareView>
      <GlassConfirmModal
        visible={pendingHttp !== null}
        title="使用未加密的连接？"
        message="此地址使用 HTTP，网络中的其他人可能看到你发送的数据。"
        confirmText="继续使用"
        cancelText="返回修改"
        danger={false}
        onConfirm={confirmHttp}
        onCancel={() => setPendingHttp(null)}
      />
    </GlassStage>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  topBar: {
    position: 'absolute',
    top: 0,
    left: 0,
    right: 0,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    paddingHorizontal: 16,
  },
  navCircle: {
    width: 42,
    height: 42,
    alignItems: 'center',
    justifyContent: 'center',
  },
  titlePill: {
    height: 42,
    paddingHorizontal: 18,
    alignItems: 'center',
    justifyContent: 'center',
  },
  navTitle: {
    fontSize: 16,
    fontWeight: '600',
    letterSpacing: -0.2,
  },
  navPlaceholder: {
    width: 42,
    height: 42,
  },
  scrollContent: {
    flexGrow: 1,
    paddingHorizontal: 20,
  },
  container: {
    width: '100%',
    maxWidth: 420,
    alignSelf: 'center',
    gap: 12,
  },
  hintRow: {
    paddingHorizontal: 6,
  },
  hintText: {
    fontSize: 12.5,
  },
  statusRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 6,
    paddingTop: 2,
  },
  statusText: {
    fontSize: 13.5,
    fontWeight: '500',
  },
  errorText: {
    fontSize: 13.5,
    textAlign: 'center',
    paddingTop: 2,
  },
  actions: {
    marginTop: 8,
    gap: 12,
  },
  primaryBtn: {
    height: 50,
    borderRadius: Radii.control,
    alignItems: 'center',
    justifyContent: 'center',
  },
  primaryBtnText: {
    color: '#FFFFFF',
    fontSize: 16,
    fontWeight: '600',
  },
  secondaryBtn: {
    height: 48,
    borderRadius: Radii.control,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 8,
  },
  secondaryBtnText: {
    fontSize: 15,
    fontWeight: '600',
  },
  resetBtn: {
    alignSelf: 'center',
    paddingHorizontal: 14,
    paddingVertical: 8,
    marginTop: 2,
  },
  resetBtnText: {
    fontSize: 14,
    fontWeight: '500',
  },
});
