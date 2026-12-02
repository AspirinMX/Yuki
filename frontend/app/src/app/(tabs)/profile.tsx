import AsyncStorage from '@react-native-async-storage/async-storage';
import Constants from 'expo-constants';
import {
  AndroidImportance,
  getExpoPushTokenAsync,
  requestPermissionsAsync,
  setNotificationChannelAsync,
} from 'expo-notifications';
import { useFocusEffect, useRouter } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import { Platform, ScrollView, StyleSheet, Switch, Text, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { BentoCard } from '@/components/glass/bento-card';
import { DOCK_RESERVED_HEIGHT } from '@/components/glass/floating-island-dock';
import {
  GlassConfirmModal,
  GlassModal,
  MODAL_INNER_RADIUS,
} from '@/components/glass/glass-modal';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { AppIcon } from '@/components/ui/app-icon';
import { AvatarBadge } from '@/components/ui/avatar-badge';
import { GlassInput, SegmentedPills } from '@/components/ui/glass-input';
import { dotApi } from '@/lib/api/dot';
import { useAuth } from '@/stores/auth-store';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { concentric, Radii, Typography, type ThemePreference } from '@/theme/tokens';

const CARD_PAD = 14;
const CARD_INNER_RADIUS = concentric(Radii.card, CARD_PAD);

const PUSH_PREF_KEY = 'dot_app_push_enabled';

const APPEARANCE_OPTIONS: readonly { value: ThemePreference; label: string }[] = [
  { value: 'system', label: '跟随系统' },
  { value: 'light', label: '浅色' },
  { value: 'dark', label: '深色' },
];

export default function ProfileScreen() {
  const { palette, preference, setPreference } = useAppTheme();
  const insets = useSafeAreaInsets();
  const router = useRouter();
  const { user, logout, updateProfile } = useAuth();
  const { assistants } = useChat();

  const [mcpEnabledCount, setMcpEnabledCount] = useState(0);
  const [pushEnabled, setPushEnabled] = useState(false);
  const [pushBusy, setPushBusy] = useState(false);

  const [editOpen, setEditOpen] = useState(false);
  const [displayName, setDisplayName] = useState(user?.display_name ?? '');
  const [savingProfile, setSavingProfile] = useState(false);

  const [logoutOpen, setLogoutOpen] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);

  useEffect(() => {
    AsyncStorage.getItem(PUSH_PREF_KEY)
      .then((val) => setPushEnabled(val === 'true'))
      .catch(() => undefined);
  }, []);

  useFocusEffect(
    useCallback(() => {
      let active = true;
      dotApi
        .listMCPServers()
        .then((res) => {
          if (!active) return;
          setMcpEnabledCount((res.items ?? []).filter((s) => s.enabled).length);
        })
        .catch(() => undefined);
      return () => {
        active = false;
      };
    }, []),
  );

  const handleTogglePush = async (next: boolean) => {
    if (pushBusy) return;
    setPushBusy(true);
    try {
      if (next) {
        if (Platform.OS === 'android') {
          await setNotificationChannelAsync('default', {
            name: '消息通知',
            importance: AndroidImportance.DEFAULT,
          });
        }
        const perms = await requestPermissionsAsync();
        if (perms.status !== 'granted') {
          setPushEnabled(false);
          return;
        }
        const projectId =
          Constants.expoConfig?.extra?.eas?.projectId ?? Constants.easConfig?.projectId;
        const tokenRes = await getExpoPushTokenAsync(
          projectId ? { projectId } : undefined,
        ).catch(() => null);
        if (tokenRes?.data) {
          await dotApi.upsertPushToken(tokenRes.data);
        }
        await AsyncStorage.setItem(PUSH_PREF_KEY, 'true');
        setPushEnabled(true);
      } else {
        await dotApi.upsertPushToken('').catch(() => undefined);
        await AsyncStorage.setItem(PUSH_PREF_KEY, 'false');
        setPushEnabled(false);
      }
    } finally {
      setPushBusy(false);
    }
  };

  const handleSaveProfile = async () => {
    const trimmed = displayName.trim();
    if (!trimmed) return;
    setSavingProfile(true);
    try {
      await updateProfile({ display_name: trimmed });
      setEditOpen(false);
    } finally {
      setSavingProfile(false);
    }
  };

  const handleConfirmLogout = async () => {
    setLoggingOut(true);
    try {
      await logout();
      setLogoutOpen(false);
      router.replace('/(auth)/login');
    } finally {
      setLoggingOut(false);
    }
  };

  const activeAssistantsCount = assistants.filter((a) => !a.archived).length;

  return (
    <ScrollView
      contentContainerStyle={{
        paddingTop: insets.top + 12,
        paddingHorizontal: 16,
        paddingBottom: insets.bottom + DOCK_RESERVED_HEIGHT + 24,
        gap: 12,
      }}
    >
      <Text style={[styles.screenTitle, { color: palette.text }]}>我的</Text>

      {/* 2×1 个人名片主卡 */}
      <BentoCard
        padding={CARD_PAD}
        onPress={() => {
          setDisplayName(user?.display_name ?? user?.username ?? '');
          setEditOpen(true);
        }}
      >
        <View style={styles.profileRow}>
          <AvatarBadge
            name={user?.display_name || user?.username || 'D'}
            seed={user?.id || 'me'}
            size={56}
          />
          <View style={styles.profileMeta}>
            <Text numberOfLines={1} style={[styles.profileName, { color: palette.text }]}>
              {user?.display_name || user?.username || 'Dot 用户'}
            </Text>
            <Text numberOfLines={1} style={[styles.profileSub, { color: palette.textSecondary }]}>
              @{user?.username} · {user?.email}
            </Text>
          </View>
          <AppIcon name="chevron-right" size={18} color={palette.textTertiary} />
        </View>
      </BentoCard>

      {/* 2×1 自定义 MCP 扩展大卡 */}
      <BentoCard padding={CARD_PAD} onPress={() => router.push('/mcp')}>
        <View style={styles.mcpHeroRow}>
          <View style={[styles.heroIcon, { backgroundColor: palette.purpleSoft }]}>
            <AppIcon name="extension" size={22} color={palette.purple} />
          </View>
          <View style={styles.mcpHeroMeta}>
            <Text style={[styles.mcpHeroTitle, { color: palette.text }]}>自定义 MCP 扩展</Text>
            <Text style={[styles.mcpHeroSub, { color: palette.textSecondary }]}>
              已启用 {mcpEnabledCount} 项
            </Text>
          </View>
          <AppIcon name="chevron-right" size={18} color={palette.textTertiary} />
        </View>
      </BentoCard>

      {/* 1×1 双磁贴：消息推送 + 联系人 */}
      <View style={styles.bentoRow}>
        <View style={styles.bentoHalf}>
          <BentoCard padding={CARD_PAD} contentStyle={styles.squareTile}>
            <View style={styles.switchHeader}>
              <View style={[styles.tileIcon, { backgroundColor: palette.accentSoft }]}>
                <AppIcon name="bell" size={20} color={palette.accent} />
              </View>
              <Switch
                value={pushEnabled}
                disabled={pushBusy}
                onValueChange={(val) => void handleTogglePush(val)}
                trackColor={{ false: palette.fillSubtle, true: palette.success }}
                thumbColor="#FFFFFF"
              />
            </View>
            <Text style={[styles.tileTitle, { color: palette.text }]}>消息通知</Text>
          </BentoCard>
        </View>

        <View style={styles.bentoHalf}>
          <BentoCard
            padding={CARD_PAD}
            onPress={() => router.replace('/(tabs)/explore')}
            contentStyle={styles.squareTile}
          >
            <View style={[styles.tileIcon, { backgroundColor: palette.successSoft }]}>
              <AppIcon name="chat-filled" size={20} color={palette.success} />
            </View>
            <View>
              <Text style={[styles.tileMetric, { color: palette.text }]}>
                {activeAssistantsCount}
              </Text>
              <Text style={[styles.tileSub, { color: palette.textSecondary }]}>我的助手</Text>
            </View>
          </BentoCard>
        </View>
      </View>

      {/* 2×1 外观模式切换卡 */}
      <BentoCard padding={CARD_PAD} contentStyle={styles.appearanceCard}>
        <View style={styles.appearanceHeader}>
          <AppIcon name="contrast" size={18} color={palette.accent} />
          <Text style={[styles.appearanceTitle, { color: palette.text }]}>外观</Text>
        </View>
        <SegmentedPills
          options={APPEARANCE_OPTIONS}
          value={preference}
          onChange={setPreference}
          outerRadius={CARD_INNER_RADIUS}
        />
      </BentoCard>

      {/* 退出登录卡 */}
      <BentoCard padding={CARD_PAD} onPress={() => setLogoutOpen(true)}>
        <View style={styles.logoutRow}>
          <AppIcon name="logout" size={18} color={palette.danger} />
          <Text style={[styles.logoutText, { color: palette.danger }]}>退出登录</Text>
        </View>
      </BentoCard>

      <GlassModal
        visible={editOpen}
        onClose={() => setEditOpen(false)}
        position="bottom"
      >
        <View style={styles.modalStack}>
          <Text style={[styles.modalTitle, { color: palette.text }]}>编辑昵称</Text>
          <GlassInput
            label="昵称"
            value={displayName}
            onChangeText={setDisplayName}
            placeholder="输入你的昵称"
          />
          <JellyPressable
            onPress={() => void handleSaveProfile()}
            disabled={savingProfile}
            haptic="medium"
          >
            <View style={[styles.saveBtn, { backgroundColor: palette.accent }]}>
              <Text style={styles.saveBtnText}>{savingProfile ? '保存中…' : '保存'}</Text>
            </View>
          </JellyPressable>
        </View>
      </GlassModal>

      <GlassConfirmModal
        visible={logoutOpen}
        title="退出登录"
        message="退出后将停止接收消息推送，重新登录即可恢复全部聊天记录。"
        confirmText="退出"
        loading={loggingOut}
        onConfirm={() => void handleConfirmLogout()}
        onCancel={() => setLogoutOpen(false)}
      />
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  screenTitle: {
    fontSize: 30,
    fontWeight: '700',
    letterSpacing: -0.5,
    marginBottom: 4,
  },
  profileRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
  },
  profileMeta: {
    flex: 1,
    gap: 4,
  },
  profileName: {
    fontSize: 20,
    fontWeight: '700',
  },
  profileSub: {
    fontSize: 13,
  },
  mcpHeroRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
  },
  heroIcon: {
    width: 44,
    height: 44,
    borderRadius: CARD_INNER_RADIUS,
    alignItems: 'center',
    justifyContent: 'center',
  },
  mcpHeroMeta: {
    flex: 1,
    gap: 3,
  },
  mcpHeroTitle: {
    fontSize: 16.5,
    fontWeight: '700',
  },
  mcpHeroSub: {
    fontSize: 13,
  },
  bentoRow: {
    flexDirection: 'row',
    gap: 12,
  },
  bentoHalf: {
    flex: 1,
  },
  squareTile: {
    minHeight: 130,
    justifyContent: 'space-between',
  },
  switchHeader: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
  },
  tileIcon: {
    width: 40,
    height: 40,
    borderRadius: CARD_INNER_RADIUS,
    alignItems: 'center',
    justifyContent: 'center',
  },
  tileTitle: {
    fontSize: 15,
    fontWeight: '700',
  },
  tileMetric: {
    fontSize: 28,
    fontWeight: '700',
    ...Typography.tabular,
  },
  tileSub: {
    fontSize: 13,
    fontWeight: '600',
    marginTop: 2,
  },
  appearanceCard: {
    gap: 12,
  },
  appearanceHeader: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
  },
  appearanceTitle: {
    fontSize: 15,
    fontWeight: '700',
  },
  logoutRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 8,
    height: 28,
  },
  logoutText: {
    fontSize: 15.5,
    fontWeight: '600',
  },
  modalStack: {
    gap: 14,
  },
  modalTitle: {
    fontSize: 18,
    fontWeight: '700',
    textAlign: 'center',
  },
  saveBtn: {
    height: 48,
    borderRadius: MODAL_INNER_RADIUS,
    alignItems: 'center',
    justifyContent: 'center',
  },
  saveBtnText: {
    color: '#FFFFFF',
    fontSize: 15.5,
    fontWeight: '700',
  },
});
