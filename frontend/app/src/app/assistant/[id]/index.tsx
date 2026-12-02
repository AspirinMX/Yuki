import { useFocusEffect, useLocalSearchParams, useRouter } from 'expo-router';
import { useCallback, useMemo, useState } from 'react';
import {
  ActivityIndicator,
  ScrollView,
  StyleSheet,
  Switch,
  Text,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { BentoCard } from '@/components/glass/bento-card';
import { GlassConfirmModal, GlassModal } from '@/components/glass/glass-modal';
import { GlassStage } from '@/components/glass/glass-stage';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { AppIcon } from '@/components/ui/app-icon';
import { AvatarBadge } from '@/components/ui/avatar-badge';
import { dotApi } from '@/lib/api/dot';
import type { Assistant, MCPServer } from '@/lib/types/api';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii, Typography } from '@/theme/tokens';

export default function AssistantDetailScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const assistantId = Array.isArray(id) ? id[0] : id;
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const { palette } = useAppTheme();
  const { assistants, upsertAssistantLocal, removeAssistantLocal, resetConversation } = useChat();

  const [detail, setDetail] = useState<Assistant | null>(null);
  const [scheduleCount, setScheduleCount] = useState<number>(0);
  const [mcpServers, setMcpServers] = useState<MCPServer[]>([]);
  const [mcpSheetOpen, setMcpSheetOpen] = useState(false);
  const [savingMcp, setSavingMcp] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);

  const assistant = useMemo(
    () => assistants.find((a) => a.id === assistantId) ?? detail,
    [assistants, assistantId, detail],
  );

  useFocusEffect(
    useCallback(() => {
      if (!assistantId) return;
      let active = true;

      Promise.all([
        dotApi.getAssistant(assistantId).catch(() => null),
        dotApi.listSchedules(assistantId).catch(() => ({ items: [] })),
        dotApi.listMCPServers().catch(() => ({ items: [] })),
      ]).then(([asst, schedRes, mcpRes]) => {
        if (!active) return;
        if (asst) {
          setDetail(asst);
          upsertAssistantLocal(asst);
        }
        const activeScheds = (schedRes.items ?? []).filter((s) => s.enabled).length;
        setScheduleCount(activeScheds);
        setMcpServers(mcpRes.items ?? []);
      });

      return () => {
        active = false;
      };
    }, [assistantId, upsertAssistantLocal]),
  );

  const handleTogglePin = async () => {
    if (!assistant) return;
    try {
      const updated = await dotApi.updateAssistant(assistant.id, { pinned: !assistant.pinned });
      setDetail(updated);
      upsertAssistantLocal(updated);
    } catch {
      // ignore
    }
  };

  const handleToggleWebSearch = async (next: boolean) => {
    if (!assistant) return;
    try {
      const updated = await dotApi.updateAssistant(assistant.id, {
        tool_config: { ...assistant.tool_config, tavily_enabled: next },
      });
      setDetail(updated);
      upsertAssistantLocal(updated);
    } catch {
      // ignore
    }
  };

  const handleToggleMcpBinding = async (serverId: string) => {
    if (!assistant || savingMcp) return;
    const current = assistant.tool_config?.mcp_ids ?? [];
    const nextIds = current.includes(serverId)
      ? current.filter((x) => x !== serverId)
      : [...current, serverId];
    setSavingMcp(true);
    try {
      const updated = await dotApi.updateAssistant(assistant.id, {
        tool_config: { ...assistant.tool_config, mcp_ids: nextIds },
      });
      setDetail(updated);
      upsertAssistantLocal(updated);
    } finally {
      setSavingMcp(false);
    }
  };

  const handleNewTopic = async () => {
    if (!assistant) return;
    await resetConversation(assistant.id).catch(() => undefined);
    router.back();
  };

  const handleDelete = async () => {
    if (!assistant) return;
    setDeleting(true);
    try {
      await dotApi.deleteAssistant(assistant.id);
      removeAssistantLocal(assistant.id);
      setDeleteOpen(false);
      router.replace('/(tabs)');
    } finally {
      setDeleting(false);
    }
  };

  const boundMcpIds = assistant?.tool_config?.mcp_ids ?? [];
  const enabledMcpServers = mcpServers.filter((s) => s.enabled);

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
        <Text style={[styles.titlePillText, { color: palette.text }]}>助手资料</Text>
      </LiquidGlassSurface>

      <JellyPressable
        compact
        onPress={() => {
          if (assistantId) {
            router.push({ pathname: '/assistant/[id]/edit', params: { id: assistantId } });
          }
        }}
      >
        <LiquidGlassSurface
          variant="island"
          radius={Radii.pill}
          floating
          contentStyle={styles.navCircle}
        >
          <AppIcon name="edit" size={18} color={palette.accent} />
        </LiquidGlassSurface>
      </JellyPressable>
    </View>
  );

  return (
    <GlassStage overlay={topOverlay}>
      {!assistant ? (
        <View style={styles.loadingCenter}>
          <ActivityIndicator size="small" color={palette.accent} />
        </View>
      ) : (
        <ScrollView
          contentContainerStyle={{
            paddingTop: insets.top + 68,
            paddingHorizontal: 16,
            paddingBottom: insets.bottom + 36,
            gap: 12,
          }}
        >
          {/* 2×1 联系人主卡 */}
          <BentoCard padding={20}>
            <View style={styles.heroCenter}>
              <AvatarBadge name={assistant.name} seed={assistant.id} size={76} />
              <Text style={[styles.heroName, { color: palette.text }]}>{assistant.name}</Text>
              {assistant.bio ? (
                <Text style={[styles.heroBio, { color: palette.textSecondary }]}>
                  {assistant.bio}
                </Text>
              ) : null}

              <View style={styles.quickRow}>
                <JellyPressable
                  onPress={() =>
                    router.replace({ pathname: '/chat/[id]', params: { id: assistant.id } })
                  }
                  style={styles.quickItem}
                >
                  <View style={[styles.quickBtn, { backgroundColor: palette.accentSoft }]}>
                    <AppIcon name="chat-filled" size={20} color={palette.accent} />
                    <Text style={[styles.quickLabel, { color: palette.accent }]}>发消息</Text>
                  </View>
                </JellyPressable>

                <JellyPressable onPress={() => void handleTogglePin()} style={styles.quickItem}>
                  <View style={[styles.quickBtn, { backgroundColor: palette.divider }]}>
                    <AppIcon
                      name={assistant.pinned ? 'pin-filled' : 'pin'}
                      size={20}
                      color={assistant.pinned ? palette.accent : palette.text}
                    />
                    <Text style={[styles.quickLabel, { color: palette.text }]}>
                      {assistant.pinned ? '已置顶' : '置顶'}
                    </Text>
                  </View>
                </JellyPressable>

                <JellyPressable
                  onPress={() =>
                    router.push({ pathname: '/assistant/[id]/edit', params: { id: assistant.id } })
                  }
                  style={styles.quickItem}
                >
                  <View style={[styles.quickBtn, { backgroundColor: palette.divider }]}>
                    <AppIcon name="edit" size={20} color={palette.text} />
                    <Text style={[styles.quickLabel, { color: palette.text }]}>设定</Text>
                  </View>
                </JellyPressable>
              </View>
            </View>
          </BentoCard>

          {/* Bento 第一行：定时任务 + MCP 扩展 */}
          <View style={styles.bentoRow}>
            <View style={styles.bentoHalf}>
              <BentoCard
                padding={16}
                onPress={() =>
                  router.push({
                    pathname: '/assistant/[id]/schedules',
                    params: { id: assistant.id },
                  })
                }
                contentStyle={styles.squareTile}
              >
                <View style={[styles.tileIconBox, { backgroundColor: palette.warningSoft }]}>
                  <AppIcon name="clock" size={22} color={palette.warning} />
                </View>
                <View>
                  <Text style={[styles.tileMetric, { color: palette.text }]}>{scheduleCount}</Text>
                  <Text style={[styles.tileTitle, { color: palette.textSecondary }]}>定时任务</Text>
                </View>
              </BentoCard>
            </View>

            <View style={styles.bentoHalf}>
              <BentoCard
                padding={16}
                onPress={() => setMcpSheetOpen(true)}
                contentStyle={styles.squareTile}
              >
                <View style={[styles.tileIconBox, { backgroundColor: palette.purpleSoft }]}>
                  <AppIcon name="extension" size={22} color={palette.purple} />
                </View>
                <View>
                  <Text style={[styles.tileMetric, { color: palette.text }]}>
                    {boundMcpIds.length}
                  </Text>
                  <Text style={[styles.tileTitle, { color: palette.textSecondary }]}>MCP 扩展</Text>
                </View>
              </BentoCard>
            </View>
          </View>

          {/* Bento 第二行：联网搜索开关 + 助手记忆 */}
          <View style={styles.bentoRow}>
            <View style={styles.bentoHalf}>
              <BentoCard padding={16} contentStyle={styles.squareTile}>
                <View style={styles.switchHeader}>
                  <View style={[styles.tileIconBox, { backgroundColor: palette.accentSoft }]}>
                    <AppIcon name="globe" size={22} color={palette.accent} />
                  </View>
                  <Switch
                    value={Boolean(assistant.tool_config?.tavily_enabled)}
                    onValueChange={(val) => void handleToggleWebSearch(val)}
                    trackColor={{ false: palette.divider, true: palette.success }}
                    thumbColor="#FFFFFF"
                  />
                </View>
                <Text style={[styles.tileTitleStrong, { color: palette.text }]}>联网搜索</Text>
              </BentoCard>
            </View>

            <View style={styles.bentoHalf}>
              <BentoCard
                padding={16}
                onPress={() =>
                  router.push({
                    pathname: '/assistant/[id]/memory',
                    params: { id: assistant.id },
                  })
                }
                contentStyle={styles.squareTile}
              >
                <View style={[styles.tileIconBox, { backgroundColor: palette.successSoft }]}>
                  <AppIcon name="brain" size={22} color={palette.success} />
                </View>
                <View style={styles.memoryFooter}>
                  <Text style={[styles.tileTitleStrong, { color: palette.text }]}>助手记忆</Text>
                  <AppIcon name="chevron-right" size={16} color={palette.textTertiary} />
                </View>
              </BentoCard>
            </View>
          </View>

          {/* 底部动作卡 */}
          <BentoCard padding={10} contentStyle={styles.actionGroup}>
            <JellyPressable onPress={() => void handleNewTopic()}>
              <View style={styles.actionRow}>
                <AppIcon name="sparkles" size={18} color={palette.accent} />
                <Text style={[styles.actionRowText, { color: palette.text }]}>开启新话题</Text>
              </View>
            </JellyPressable>

            <View style={[styles.sep, { backgroundColor: palette.divider }]} />

            <JellyPressable onPress={() => setDeleteOpen(true)}>
              <View style={styles.actionRow}>
                <AppIcon name="trash" size={18} color={palette.danger} />
                <Text style={[styles.actionRowText, { color: palette.danger }]}>删除助手</Text>
              </View>
            </JellyPressable>
          </BentoCard>
        </ScrollView>
      )}

      <GlassModal
        visible={mcpSheetOpen}
        onClose={() => setMcpSheetOpen(false)}
        position="bottom"
      >
        <View style={styles.sheetBox}>
          <Text style={[styles.sheetTitle, { color: palette.text }]}>MCP 扩展</Text>

          {enabledMcpServers.length === 0 ? (
            <View style={styles.emptyMcp}>
              <Text style={[styles.emptyMcpText, { color: palette.textSecondary }]}>
                尚未添加可用的 MCP 扩展
              </Text>
              <JellyPressable
                onPress={() => {
                  setMcpSheetOpen(false);
                  router.push('/mcp');
                }}
              >
                <View style={[styles.goMcpBtn, { backgroundColor: palette.accent }]}>
                  <Text style={styles.goMcpText}>前往添加</Text>
                </View>
              </JellyPressable>
            </View>
          ) : (
            <>
              <View style={styles.mcpList}>
                {enabledMcpServers.map((srv) => {
                  const active = boundMcpIds.includes(srv.id);
                  return (
                    <JellyPressable
                      key={srv.id}
                      onPress={() => void handleToggleMcpBinding(srv.id)}
                      disabled={savingMcp}
                    >
                      <View
                        style={[
                          styles.mcpRow,
                          {
                            backgroundColor: active ? palette.accentSoft : palette.divider,
                          },
                        ]}
                      >
                        <AppIcon
                          name="extension"
                          size={18}
                          color={active ? palette.accent : palette.textSecondary}
                        />
                        <Text
                          numberOfLines={1}
                          style={[styles.mcpRowName, { color: palette.text }]}
                        >
                          {srv.name}
                        </Text>
                        {active ? <AppIcon name="check" size={18} color={palette.accent} /> : null}
                      </View>
                    </JellyPressable>
                  );
                })}
              </View>

              <JellyPressable
                onPress={() => {
                  setMcpSheetOpen(false);
                  router.push('/mcp');
                }}
              >
                <View style={styles.manageMcpLink}>
                  <Text style={[styles.manageMcpText, { color: palette.accent }]}>
                    管理全部 MCP 扩展
                  </Text>
                </View>
              </JellyPressable>
            </>
          )}
        </View>
      </GlassModal>

      <GlassConfirmModal
        visible={deleteOpen}
        title={assistant ? `删除 ${assistant.name}` : '删除助手'}
        message="删除后该助手及全部聊天记录与定时任务将被移除且无法恢复。"
        confirmText="删除"
        loading={deleting}
        onConfirm={() => void handleDelete()}
        onCancel={() => setDeleteOpen(false)}
      />
    </GlassStage>
  );
}

const styles = StyleSheet.create({
  loadingCenter: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
  },
  topBar: {
    position: 'absolute',
    top: 0,
    left: 0,
    right: 0,
    paddingHorizontal: 14,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    zIndex: 20,
  },
  navCircle: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  titlePill: {
    paddingHorizontal: 18,
    height: 40,
    alignItems: 'center',
    justifyContent: 'center',
  },
  titlePillText: {
    fontSize: 15,
    fontWeight: '700',
  },
  heroCenter: {
    alignItems: 'center',
    gap: 8,
  },
  heroName: {
    fontSize: 22,
    fontWeight: '700',
    marginTop: 4,
  },
  heroBio: {
    fontSize: 14,
    textAlign: 'center',
    lineHeight: 20,
  },
  quickRow: {
    flexDirection: 'row',
    gap: 10,
    width: '100%',
    marginTop: 12,
  },
  quickItem: {
    flex: 1,
  },
  quickBtn: {
    height: 58,
    borderRadius: Radii.md,
    alignItems: 'center',
    justifyContent: 'center',
    gap: 4,
  },
  quickLabel: {
    fontSize: 12,
    fontWeight: '600',
  },
  bentoRow: {
    flexDirection: 'row',
    gap: 12,
  },
  bentoHalf: {
    flex: 1,
  },
  squareTile: {
    minHeight: 132,
    justifyContent: 'space-between',
  },
  tileIconBox: {
    width: 42,
    height: 42,
    borderRadius: Radii.inner,
    alignItems: 'center',
    justifyContent: 'center',
  },
  tileMetric: {
    fontSize: 28,
    fontWeight: '700',
    ...Typography.tabular,
  },
  tileTitle: {
    fontSize: 13,
    fontWeight: '600',
    marginTop: 2,
  },
  tileTitleStrong: {
    fontSize: 15,
    fontWeight: '700',
  },
  switchHeader: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
  },
  memoryFooter: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
  },
  actionGroup: {
    gap: 2,
  },
  actionRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    paddingHorizontal: 12,
    height: 46,
  },
  actionRowText: {
    fontSize: 15,
    fontWeight: '600',
  },
  sep: {
    height: 1,
    marginHorizontal: 12,
  },
  sheetBox: {
    gap: 14,
  },
  sheetTitle: {
    fontSize: 17,
    fontWeight: '700',
    textAlign: 'center',
  },
  emptyMcp: {
    alignItems: 'center',
    gap: 14,
    paddingVertical: 12,
  },
  emptyMcpText: {
    fontSize: 14,
  },
  goMcpBtn: {
    height: 42,
    paddingHorizontal: 22,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  goMcpText: {
    color: '#FFFFFF',
    fontSize: 14,
    fontWeight: '600',
  },
  mcpList: {
    gap: 8,
  },
  mcpRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    paddingHorizontal: 14,
    height: 48,
    borderRadius: 16,
  },
  mcpRowName: {
    flex: 1,
    fontSize: 15,
    fontWeight: '600',
  },
  manageMcpLink: {
    alignItems: 'center',
    paddingVertical: 6,
  },
  manageMcpText: {
    fontSize: 14,
    fontWeight: '600',
  },
});
