import { useRouter } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import {
  ActivityIndicator,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { BentoCard } from '@/components/glass/bento-card';
import { DOCK_RESERVED_HEIGHT } from '@/components/glass/floating-island-dock';
import { GlassModal, MODAL_INNER_RADIUS } from '@/components/glass/glass-modal';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { AppIcon } from '@/components/ui/app-icon';
import { AvatarBadge } from '@/components/ui/avatar-badge';
import { dotApi } from '@/lib/api/dot';
import type { AssistantTemplate } from '@/lib/types/api';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { concentric, Radii } from '@/theme/tokens';

const FEATURED_TAG_RADIUS = concentric(Radii.card, 16);
const CUSTOM_ICON_RADIUS = concentric(Radii.card, 14);

export default function ExploreScreen() {
  const { palette } = useAppTheme();
  const insets = useSafeAreaInsets();
  const router = useRouter();
  const { upsertAssistantLocal } = useChat();

  const [templates, setTemplates] = useState<AssistantTemplate[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [preview, setPreview] = useState<AssistantTemplate | null>(null);
  const [creating, setCreating] = useState(false);

  const loadTemplates = useCallback(async (isRefresh = false) => {
    if (isRefresh) setRefreshing(true);
    try {
      const res = await dotApi.listTemplates();
      const sorted = [...(res.items ?? [])].sort((a, b) => a.sort_order - b.sort_order);
      setTemplates(sorted);
    } catch {
      // ignore
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    let active = true;
    dotApi
      .listTemplates()
      .then((res) => {
        if (!active) return;
        const sorted = [...(res.items ?? [])].sort((a, b) => a.sort_order - b.sort_order);
        setTemplates(sorted);
      })
      .catch(() => undefined)
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, []);

  const handleStartFromTemplate = async (tpl: AssistantTemplate) => {
    setCreating(true);
    try {
      const created = await dotApi.createAssistant({ template_id: tpl.id });
      upsertAssistantLocal(created);
      setPreview(null);
      router.push({ pathname: '/chat/[id]', params: { id: created.id } });
    } finally {
      setCreating(false);
    }
  };

  const featured = templates[0] ?? null;
  const rest = templates.slice(1);

  return (
    <ScrollView
      contentContainerStyle={{
        paddingTop: insets.top + 12,
        paddingHorizontal: 16,
        paddingBottom: insets.bottom + DOCK_RESERVED_HEIGHT + 24,
        gap: 12,
      }}
      refreshControl={
        <RefreshControl
          refreshing={refreshing}
          onRefresh={() => void loadTemplates(true)}
          tintColor={palette.accent}
        />
      }
    >
      <View style={styles.headerRow}>
        <Text style={[styles.screenTitle, { color: palette.text }]}>发现</Text>
        <JellyPressable onPress={() => router.push('/assistant/new')}>
          <View
            style={[
              styles.createPill,
              {
                backgroundColor: palette.cardSurface,
                borderColor: palette.cardBorder,
              },
            ]}
          >
            <AppIcon name="plus" size={16} color={palette.accent} />
            <Text style={[styles.createPillText, { color: palette.accent }]}>自定义助手</Text>
          </View>
        </JellyPressable>
      </View>

      {loading ? (
        <View style={styles.loadingBox}>
          <ActivityIndicator size="small" color={palette.accent} />
        </View>
      ) : (
        <>
          {featured ? (
            <BentoCard padding={16} onPress={() => setPreview(featured)}>
              <View style={styles.featuredTop}>
                <AvatarBadge
                  name={featured.name}
                  seed={featured.id}
                  imageUrl={featured.avatar_url || null}
                  size={58}
                />
                <View style={[styles.featuredTag, { backgroundColor: palette.accentSoft }]}>
                  <AppIcon name="sparkles" size={13} color={palette.accent} />
                  <Text style={[styles.featuredTagText, { color: palette.accent }]}>精选</Text>
                </View>
              </View>
              <Text style={[styles.featuredName, { color: palette.text }]}>{featured.name}</Text>
              {featured.bio ? (
                <Text
                  numberOfLines={2}
                  style={[styles.featuredBio, { color: palette.textSecondary }]}
                >
                  {featured.bio}
                </Text>
              ) : null}
            </BentoCard>
          ) : null}

          {rest.length > 0 ? (
            <View style={styles.gridWrap}>
              {rest.map((tpl) => (
                <View key={tpl.id} style={styles.gridHalf}>
                  <BentoCard
                    padding={14}
                    onPress={() => setPreview(tpl)}
                    contentStyle={styles.tileInner}
                  >
                    <AvatarBadge
                      name={tpl.name}
                      seed={tpl.id}
                      imageUrl={tpl.avatar_url || null}
                      size={46}
                    />
                    <Text numberOfLines={1} style={[styles.tileName, { color: palette.text }]}>
                      {tpl.name}
                    </Text>
                    <Text
                      numberOfLines={2}
                      style={[styles.tileBio, { color: palette.textSecondary }]}
                    >
                      {tpl.bio || '即刻添加到消息列表'}
                    </Text>
                  </BentoCard>
                </View>
              ))}
            </View>
          ) : null}

          <BentoCard padding={14} onPress={() => router.push('/assistant/new')}>
            <View style={styles.customBanner}>
              <View style={[styles.customIcon, { backgroundColor: palette.purpleSoft }]}>
                <AppIcon name="sparkles" size={22} color={palette.purple} />
              </View>
              <View style={styles.customMeta}>
                <Text style={[styles.customTitle, { color: palette.text }]}>打造专属助手</Text>
                <Text style={[styles.customSub, { color: palette.textSecondary }]}>
                  自由设定性格、联网能力与自定义 MCP
                </Text>
              </View>
              <AppIcon name="chevron-right" size={18} color={palette.textTertiary} />
            </View>
          </BentoCard>
        </>
      )}

      <GlassModal
        visible={preview !== null}
        onClose={() => setPreview(null)}
        position="bottom"
      >
        {preview ? (
          <View style={styles.previewSheet}>
            <AvatarBadge
              name={preview.name}
              seed={preview.id}
              imageUrl={preview.avatar_url || null}
              size={64}
            />
            <Text style={[styles.previewName, { color: palette.text }]}>{preview.name}</Text>
            {preview.bio ? (
              <Text style={[styles.previewBio, { color: palette.textSecondary }]}>
                {preview.bio}
              </Text>
            ) : null}

            <View style={styles.previewChips}>
              {preview.default_tool_config?.tavily_enabled ? (
                <View style={[styles.capChip, { backgroundColor: palette.accentSoft }]}>
                  <AppIcon name="globe" size={14} color={palette.accent} />
                  <Text style={[styles.capChipText, { color: palette.accent }]}>支持联网</Text>
                </View>
              ) : null}
              <View style={[styles.capChip, { backgroundColor: palette.successSoft }]}>
                <AppIcon name="clock" size={14} color={palette.success} />
                <Text style={[styles.capChipText, { color: palette.success }]}>支持定时提醒</Text>
              </View>
            </View>

            <JellyPressable
              onPress={() => void handleStartFromTemplate(preview)}
              disabled={creating}
              haptic="medium"
              style={styles.fullWidth}
            >
              <View style={[styles.startBtn, { backgroundColor: palette.accent }]}>
                <Text style={styles.startBtnText}>
                  {creating ? '添加中…' : '添加并开始聊天'}
                </Text>
              </View>
            </JellyPressable>
          </View>
        ) : null}
      </GlassModal>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  headerRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    marginBottom: 4,
  },
  screenTitle: {
    fontSize: 30,
    fontWeight: '700',
    letterSpacing: -0.5,
  },
  createPill: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 5,
    paddingHorizontal: 13,
    height: 36,
    borderRadius: Radii.pill,
    borderWidth: StyleSheet.hairlineWidth,
  },
  createPillText: {
    fontSize: 13,
    fontWeight: '600',
  },
  loadingBox: {
    paddingVertical: 64,
    alignItems: 'center',
  },
  featuredTop: {
    flexDirection: 'row',
    alignItems: 'flex-start',
    justifyContent: 'space-between',
    marginBottom: 14,
  },
  featuredTag: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 4,
    paddingHorizontal: 10,
    paddingVertical: 5,
    borderRadius: FEATURED_TAG_RADIUS,
  },
  featuredTagText: {
    fontSize: 12,
    fontWeight: '700',
  },
  featuredName: {
    fontSize: 20,
    fontWeight: '700',
    marginBottom: 6,
  },
  featuredBio: {
    fontSize: 14,
    lineHeight: 20,
  },
  gridWrap: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    marginHorizontal: -6,
  },
  gridHalf: {
    width: '50%',
    paddingHorizontal: 6,
    marginBottom: 12,
  },
  tileInner: {
    minHeight: 146,
    justifyContent: 'space-between',
    gap: 8,
  },
  tileName: {
    fontSize: 16,
    fontWeight: '700',
    marginTop: 4,
  },
  tileBio: {
    fontSize: 12.5,
    lineHeight: 18,
  },
  customBanner: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  customIcon: {
    width: 44,
    height: 44,
    borderRadius: CUSTOM_ICON_RADIUS,
    alignItems: 'center',
    justifyContent: 'center',
  },
  customMeta: {
    flex: 1,
    gap: 3,
  },
  customTitle: {
    fontSize: 15.5,
    fontWeight: '700',
  },
  customSub: {
    fontSize: 12.5,
  },
  previewSheet: {
    alignItems: 'center',
    gap: 12,
  },
  previewName: {
    fontSize: 21,
    fontWeight: '700',
  },
  previewBio: {
    fontSize: 14,
    lineHeight: 21,
    textAlign: 'center',
  },
  previewChips: {
    flexDirection: 'row',
    gap: 8,
    marginVertical: 4,
  },
  capChip: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 5,
    paddingHorizontal: 12,
    paddingVertical: 6,
    borderRadius: Radii.pill,
  },
  capChipText: {
    fontSize: 12.5,
    fontWeight: '600',
  },
  fullWidth: {
    width: '100%',
    marginTop: 6,
  },
  startBtn: {
    height: 50,
    borderRadius: MODAL_INNER_RADIUS,
    alignItems: 'center',
    justifyContent: 'center',
  },
  startBtnText: {
    color: '#FFFFFF',
    fontSize: 16,
    fontWeight: '700',
  },
});
