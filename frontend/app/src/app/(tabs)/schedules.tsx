import * as Haptics from 'expo-haptics';
import { useFocusEffect, useRouter } from 'expo-router';
import { useCallback, useMemo, useState } from 'react';
import {
  ActivityIndicator,
  Platform,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Switch,
  Text,
  View,
} from 'react-native';
import ReanimatedSwipeable from 'react-native-gesture-handler/ReanimatedSwipeable';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { BentoCard } from '@/components/glass/bento-card';
import { DOCK_RESERVED_HEIGHT } from '@/components/glass/floating-island-dock';
import { GlassConfirmModal } from '@/components/glass/glass-modal';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import {
  SCHEDULE_PRESETS,
  ScheduleEditorModal,
  type SchedulePreset,
} from '@/components/schedules/schedule-editor-modal';
import { AppIcon } from '@/components/ui/app-icon';
import { AvatarBadge } from '@/components/ui/avatar-badge';
import { dotApi } from '@/lib/api/dot';
import { formatScheduleHuman } from '@/lib/formatters/chat';
import type { Assistant, AssistantSchedule } from '@/lib/types/api';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii, Typography } from '@/theme/tokens';

export default function GlobalSchedulesScreen() {
  const { palette } = useAppTheme();
  const insets = useSafeAreaInsets();
  const router = useRouter();
  const { assistants } = useChat();

  const activeAssistants = useMemo(
    () => assistants.filter((a) => !a.archived),
    [assistants],
  );

  const assistantMap = useMemo(() => {
    const map = new Map<string, Assistant>();
    for (const a of activeAssistants) {
      map.set(a.id, a);
    }
    return map;
  }, [activeAssistants]);

  const [items, setItems] = useState<AssistantSchedule[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [filterAssistantId, setFilterAssistantId] = useState<string>('all');

  const [editorOpen, setEditorOpen] = useState(false);
  const [editing, setEditing] = useState<AssistantSchedule | null>(null);
  const [presetDraft, setPresetDraft] = useState<SchedulePreset | null>(null);

  const [deleteTarget, setDeleteTarget] = useState<AssistantSchedule | null>(null);
  const [deleting, setDeleting] = useState(false);

  const loadAll = useCallback(async (isRefresh = false) => {
    if (isRefresh) setRefreshing(true);
    try {
      const res = await dotApi.listAllSchedules();
      setItems(res.items ?? []);
    } catch {
      // ignore
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useFocusEffect(
    useCallback(() => {
      void loadAll(false);
    }, [loadAll]),
  );

  const filteredItems = useMemo(() => {
    const base =
      filterAssistantId === 'all'
        ? items
        : items.filter((s) => s.assistant_id === filterAssistantId);
    return [...base].sort((a, b) => {
      if (a.enabled !== b.enabled) return a.enabled ? -1 : 1;
      return b.created_at.localeCompare(a.created_at);
    });
  }, [items, filterAssistantId]);

  const enabledCount = useMemo(
    () => items.filter((s) => s.enabled).length,
    [items],
  );

  const openCreate = (preset: SchedulePreset | null = null) => {
    setEditing(null);
    setPresetDraft(preset);
    setEditorOpen(true);
  };

  const openEdit = (sched: AssistantSchedule) => {
    setEditing(sched);
    setPresetDraft(null);
    setEditorOpen(true);
  };

  const handleToggleEnabled = async (sched: AssistantSchedule, next: boolean) => {
    if (Platform.OS !== 'web') {
      Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Light).catch(() => undefined);
    }
    setItems((prev) => prev.map((s) => (s.id === sched.id ? { ...s, enabled: next } : s)));
    try {
      await dotApi.updateSchedule(sched.id, { enabled: next });
    } catch {
      setItems((prev) => prev.map((s) => (s.id === sched.id ? { ...s, enabled: !next } : s)));
    }
  };

  const handleDelete = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      await dotApi.deleteSchedule(deleteTarget.id);
      setItems((prev) => prev.filter((s) => s.id !== deleteTarget.id));
      setDeleteTarget(null);
    } finally {
      setDeleting(false);
    }
  };

  const defaultCreateAssistantId =
    filterAssistantId !== 'all' ? filterAssistantId : activeAssistants[0]?.id;

  return (
    <View style={styles.container}>
      <ScrollView
        contentContainerStyle={{
          paddingTop: insets.top + 12,
          paddingHorizontal: 16,
          paddingBottom: insets.bottom + DOCK_RESERVED_HEIGHT + 24,
          gap: 12,
          flexGrow: 1,
        }}
        refreshControl={
          <RefreshControl
            refreshing={refreshing}
            onRefresh={() => void loadAll(true)}
            tintColor={palette.accent}
          />
        }
      >
        {/* 顶栏标题 + 活跃计数 + 快速新建 */}
        <View style={styles.topRow}>
          <View style={styles.titleCluster}>
            <Text style={[styles.screenTitle, { color: palette.text }]}>定时</Text>
            {enabledCount > 0 ? (
              <View style={[styles.countChip, { backgroundColor: palette.accentSoft }]}>
                <Text style={[styles.countChipText, { color: palette.accent }]}>
                  进行中 {enabledCount}
                </Text>
              </View>
            ) : null}
          </View>

          {activeAssistants.length > 0 ? (
            <JellyPressable compact onPress={() => openCreate(null)}>
              <View style={[styles.addBtn, { backgroundColor: palette.cardSurface }]}>
                <AppIcon name="plus" size={20} color={palette.accent} />
              </View>
            </JellyPressable>
          ) : null}
        </View>

        {/* 按助手快速筛选条 */}
        {activeAssistants.length > 1 ? (
          <ScrollView
            horizontal
            showsHorizontalScrollIndicator={false}
            contentContainerStyle={styles.filterStrip}
          >
            <JellyPressable compact onPress={() => setFilterAssistantId('all')}>
              <View
                style={[
                  styles.filterChip,
                  {
                    backgroundColor:
                      filterAssistantId === 'all' ? palette.accent : palette.cardSurface,
                  },
                ]}
              >
                <Text
                  style={[
                    styles.filterChipText,
                    { color: filterAssistantId === 'all' ? '#FFFFFF' : palette.text },
                  ]}
                >
                  全部 ({items.length})
                </Text>
              </View>
            </JellyPressable>

            {activeAssistants.map((a) => {
              const active = filterAssistantId === a.id;
              const count = items.filter((s) => s.assistant_id === a.id).length;
              return (
                <JellyPressable
                  key={a.id}
                  compact
                  onPress={() => setFilterAssistantId(a.id)}
                >
                  <View
                    style={[
                      styles.filterAssistantChip,
                      { backgroundColor: active ? palette.accent : palette.cardSurface },
                    ]}
                  >
                    <AvatarBadge name={a.name} seed={a.id} size={22} />
                    <Text
                      numberOfLines={1}
                      style={[
                        styles.filterChipText,
                        { color: active ? '#FFFFFF' : palette.text },
                      ]}
                    >
                      {a.name}
                      {count > 0 ? ` · ${count}` : ''}
                    </Text>
                  </View>
                </JellyPressable>
              );
            })}
          </ScrollView>
        ) : null}

        {loading ? (
          <View style={styles.centerPad}>
            <ActivityIndicator size="small" color={palette.accent} />
          </View>
        ) : activeAssistants.length === 0 ? (
          <View style={styles.emptyBox}>
            <View style={[styles.emptyIcon, { backgroundColor: palette.warningSoft }]}>
              <AppIcon name="clock" size={28} color={palette.warning} />
            </View>
            <Text style={[styles.emptyTitle, { color: palette.text }]}>先创建一位助手</Text>
            <JellyPressable onPress={() => router.push('/assistant/new')}>
              <View style={[styles.emptyPrimaryBtn, { backgroundColor: palette.accent }]}>
                <Text style={styles.emptyPrimaryText}>创建助手</Text>
              </View>
            </JellyPressable>
          </View>
        ) : filteredItems.length === 0 ? (
          <View style={styles.emptyBox}>
            <View style={[styles.emptyIcon, { backgroundColor: palette.warningSoft }]}>
              <AppIcon name="clock" size={28} color={palette.warning} />
            </View>
            <Text style={[styles.emptyTitle, { color: palette.text }]}>还没有定时任务</Text>

            <View style={styles.quickPresetCol}>
              {SCHEDULE_PRESETS.map((preset) => (
                <JellyPressable
                  key={preset.id}
                  onPress={() => openCreate(preset)}
                  style={styles.fullWidth}
                >
                  <View
                    style={[styles.quickPresetRow, { backgroundColor: palette.cardSurface }]}
                  >
                    <View style={styles.quickPresetMeta}>
                      <Text style={[styles.quickPresetTitle, { color: palette.text }]}>
                        {preset.label}
                      </Text>
                      <Text
                        numberOfLines={1}
                        style={[styles.quickPresetSub, { color: palette.textSecondary }]}
                      >
                        {preset.prompt}
                      </Text>
                    </View>
                    <AppIcon name="plus" size={18} color={palette.accent} />
                  </View>
                </JellyPressable>
              ))}
            </View>

            <JellyPressable onPress={() => openCreate(null)}>
              <View style={[styles.emptyPrimaryBtn, { backgroundColor: palette.accent }]}>
                <Text style={styles.emptyPrimaryText}>自定义定时任务</Text>
              </View>
            </JellyPressable>
          </View>
        ) : (
          filteredItems.map((sched) => {
            const owner = assistantMap.get(sched.assistant_id);
            return (
              <View key={sched.id} style={styles.swipeContainer}>
                <ReanimatedSwipeable
                  friction={2}
                  overshootLeft={false}
                  overshootRight={false}
                  renderLeftActions={(_progress, _translation, swipeable) => (
                    <Pressable
                      onPress={() => {
                        swipeable.close();
                        void handleToggleEnabled(sched, !sched.enabled);
                      }}
                      style={[
                        styles.swipeActionLeft,
                        {
                          backgroundColor: sched.enabled
                            ? palette.textTertiary
                            : palette.success,
                        },
                      ]}
                    >
                      <AppIcon
                        name={sched.enabled ? 'stop' : 'check'}
                        size={19}
                        color="#FFFFFF"
                      />
                      <Text style={styles.swipeActionText}>
                        {sched.enabled ? '暂停' : '启用'}
                      </Text>
                    </Pressable>
                  )}
                  renderRightActions={(_progress, _translation, swipeable) => (
                    <Pressable
                      onPress={() => {
                        swipeable.close();
                        setDeleteTarget(sched);
                      }}
                      style={[styles.swipeActionRight, { backgroundColor: palette.danger }]}
                    >
                      <AppIcon name="trash" size={19} color="#FFFFFF" />
                      <Text style={styles.swipeActionText}>删除</Text>
                    </Pressable>
                  )}
                >
                  <BentoCard padding={14} onPress={() => openEdit(sched)}>
                    <View style={styles.schedTop}>
                      <View style={styles.schedLeft}>
                        <Text
                          style={[
                            styles.schedTime,
                            { color: sched.enabled ? palette.text : palette.textTertiary },
                          ]}
                        >
                          {formatScheduleHuman(sched)}
                        </Text>
                        <Text
                          numberOfLines={1}
                          style={[styles.schedName, { color: palette.text }]}
                        >
                          {sched.name}
                        </Text>
                      </View>

                      <Switch
                        value={sched.enabled}
                        onValueChange={(val) => void handleToggleEnabled(sched, val)}
                        trackColor={{ false: palette.fillSubtle, true: palette.success }}
                        thumbColor="#FFFFFF"
                      />
                    </View>

                    <Text
                      numberOfLines={2}
                      style={[styles.schedPayload, { color: palette.textSecondary }]}
                    >
                      {sched.prompt_payload}
                    </Text>

                    {owner ? (
                      <View style={styles.cardFooter}>
                        <JellyPressable
                          compact
                          onPress={() =>
                            router.push({ pathname: '/chat/[id]', params: { id: owner.id } })
                          }
                        >
                          <View
                            style={[
                              styles.ownerChip,
                              { backgroundColor: palette.fillSecondary },
                            ]}
                          >
                            <AvatarBadge name={owner.name} seed={owner.id} size={18} />
                            <Text
                              numberOfLines={1}
                              style={[styles.ownerName, { color: palette.textSecondary }]}
                            >
                              {owner.name}
                            </Text>
                            <AppIcon
                              name="chevron-right"
                              size={12}
                              color={palette.textTertiary}
                            />
                          </View>
                        </JellyPressable>
                      </View>
                    ) : null}
                  </BentoCard>
                </ReanimatedSwipeable>
              </View>
            );
          })
        )}
      </ScrollView>

      <ScheduleEditorModal
        visible={editorOpen}
        editing={editing}
        assistants={activeAssistants}
        initialAssistantId={defaultCreateAssistantId}
        initialPreset={presetDraft}
        onClose={() => setEditorOpen(false)}
        onSaved={() => void loadAll(false)}
      />

      <GlassConfirmModal
        visible={deleteTarget !== null}
        title={deleteTarget ? `删除「${deleteTarget.name}」` : '删除定时任务'}
        message="删除后助手将不再按此计划主动提醒你。"
        confirmText="删除"
        loading={deleting}
        onConfirm={() => void handleDelete()}
        onCancel={() => setDeleteTarget(null)}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1 },
  topRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    marginBottom: 2,
  },
  titleCluster: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
  },
  screenTitle: {
    fontSize: 30,
    fontWeight: '700',
    letterSpacing: -0.5,
  },
  countChip: {
    paddingHorizontal: 10,
    paddingVertical: 4,
    borderRadius: Radii.pill,
  },
  countChipText: {
    fontSize: 12,
    fontWeight: '600',
    ...Typography.tabular,
  },
  addBtn: {
    width: 38,
    height: 38,
    borderRadius: 19,
    alignItems: 'center',
    justifyContent: 'center',
  },
  filterStrip: {
    gap: 8,
    paddingVertical: 2,
  },
  filterChip: {
    height: 34,
    paddingHorizontal: 14,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  filterAssistantChip: {
    height: 34,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    paddingLeft: 6,
    paddingRight: 12,
    borderRadius: Radii.pill,
  },
  filterChipText: {
    fontSize: 13,
    fontWeight: '600',
    maxWidth: 110,
  },
  centerPad: {
    paddingVertical: 64,
    alignItems: 'center',
  },
  emptyBox: {
    alignItems: 'center',
    gap: 14,
    paddingTop: 32,
  },
  emptyIcon: {
    width: 60,
    height: 60,
    borderRadius: 30,
    alignItems: 'center',
    justifyContent: 'center',
  },
  emptyTitle: {
    fontSize: 17,
    fontWeight: '600',
  },
  quickPresetCol: {
    width: '100%',
    gap: 10,
    marginTop: 4,
  },
  fullWidth: {
    width: '100%',
  },
  quickPresetRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 12,
    paddingHorizontal: 16,
    paddingVertical: 14,
    borderRadius: 20,
  },
  quickPresetMeta: {
    flex: 1,
    gap: 3,
  },
  quickPresetTitle: {
    fontSize: 15,
    fontWeight: '600',
  },
  quickPresetSub: {
    fontSize: 13,
  },
  emptyPrimaryBtn: {
    height: 44,
    paddingHorizontal: 22,
    borderRadius: Radii.control,
    alignItems: 'center',
    justifyContent: 'center',
    marginTop: 4,
  },
  emptyPrimaryText: {
    color: '#FFFFFF',
    fontSize: 14.5,
    fontWeight: '600',
  },
  swipeContainer: {
    borderRadius: Radii.card,
    overflow: 'hidden',
  },
  swipeActionLeft: {
    width: 78,
    alignItems: 'center',
    justifyContent: 'center',
    gap: 4,
  },
  swipeActionRight: {
    width: 78,
    alignItems: 'center',
    justifyContent: 'center',
    gap: 4,
  },
  swipeActionText: {
    color: '#FFFFFF',
    fontSize: 12,
    fontWeight: '600',
  },
  schedTop: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 12,
  },
  schedLeft: {
    flex: 1,
    gap: 2,
  },
  schedTime: {
    fontSize: 21,
    fontWeight: '700',
    ...Typography.tabular,
  },
  schedName: {
    fontSize: 15,
    fontWeight: '600',
  },
  schedPayload: {
    fontSize: 13.5,
    lineHeight: 19,
    marginTop: 8,
  },
  cardFooter: {
    flexDirection: 'row',
    alignItems: 'center',
    marginTop: 10,
  },
  ownerChip: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    paddingLeft: 4,
    paddingRight: 8,
    paddingVertical: 4,
    borderRadius: Radii.pill,
  },
  ownerName: {
    fontSize: 12,
    fontWeight: '600',
    maxWidth: 130,
  },
});
