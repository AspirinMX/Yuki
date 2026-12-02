import { useRouter } from 'expo-router';
import { useMemo, useState } from 'react';
import {
  FlatList,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { BentoCard } from '@/components/glass/bento-card';
import { DOCK_RESERVED_HEIGHT } from '@/components/glass/floating-island-dock';
import { GlassConfirmModal, GlassModal } from '@/components/glass/glass-modal';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { AppIcon } from '@/components/ui/app-icon';
import { AvatarBadge } from '@/components/ui/avatar-badge';
import { dotApi } from '@/lib/api/dot';
import {
  formatAssistantLiveStatus,
  formatMessagePreview,
  formatRelativeTime,
} from '@/lib/formatters/chat';
import type { Assistant } from '@/lib/types/api';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii, Typography } from '@/theme/tokens';

export default function ChatsScreen() {
  const { palette } = useAppTheme();
  const insets = useSafeAreaInsets();
  const router = useRouter();
  const {
    assistants,
    bootstrapping,
    wsState,
    activeRuns,
    refreshBootstrap,
    upsertAssistantLocal,
    removeAssistantLocal,
  } = useChat();

  const [query, setQuery] = useState('');
  const [menuTarget, setMenuTarget] = useState<Assistant | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Assistant | null>(null);
  const [deleting, setDeleting] = useState(false);

  const visibleList = useMemo(() => {
    const q = query.trim().toLowerCase();
    return assistants.filter((a) => {
      if (a.archived) return false;
      if (!q) return true;
      return (
        a.name.toLowerCase().includes(q) ||
        a.bio.toLowerCase().includes(q) ||
        formatMessagePreview(a.last_message).toLowerCase().includes(q)
      );
    });
  }, [assistants, query]);

  const pinnedList = useMemo(
    () => visibleList.filter((a) => a.pinned),
    [visibleList],
  );

  const handleTogglePin = async (assistant: Assistant) => {
    setMenuTarget(null);
    try {
      const updated = await dotApi.updateAssistant(assistant.id, { pinned: !assistant.pinned });
      upsertAssistantLocal(updated);
    } catch {
      // ignore
    }
  };

  const handleConfirmDelete = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      await dotApi.deleteAssistant(deleteTarget.id);
      removeAssistantLocal(deleteTarget.id);
      setDeleteTarget(null);
    } finally {
      setDeleting(false);
    }
  };

  const renderRow = ({ item }: { item: Assistant }) => {
    const liveText = formatAssistantLiveStatus(item.status, activeRuns[item.id]?.toolName);
    const preview = liveText || formatMessagePreview(item.last_message);
    const timeText = formatRelativeTime(item.last_message_at ?? item.updated_at);
    const isBusy = Boolean(liveText);

    return (
      <BentoCard
        padding={12}
        style={styles.chatCard}
        onPress={() => router.push({ pathname: '/chat/[id]', params: { id: item.id } })}
        onLongPress={() => setMenuTarget(item)}
      >
        <View style={styles.chatRow}>
          <AvatarBadge
            name={item.name}
            seed={item.id}
            size={52}
            online={isBusy}
            dotColor={palette.accent}
          />

          <View style={styles.chatMeta}>
            <View style={styles.chatTopLine}>
              <View style={styles.nameRow}>
                {item.pinned ? (
                  <AppIcon name="pin-filled" size={13} color={palette.accent} />
                ) : null}
                <Text numberOfLines={1} style={[styles.chatName, { color: palette.text }]}>
                  {item.name}
                </Text>
              </View>
              <Text style={[styles.chatTime, { color: palette.textTertiary }]}>{timeText}</Text>
            </View>

            <View style={styles.chatBottomLine}>
              <Text
                numberOfLines={1}
                style={[
                  styles.chatPreview,
                  { color: isBusy ? palette.accent : palette.textSecondary },
                ]}
              >
                {preview}
              </Text>
              {item.unread_count > 0 ? (
                <View style={[styles.unreadPill, { backgroundColor: palette.accent }]}>
                  <Text style={styles.unreadText}>
                    {item.unread_count > 99 ? '99+' : item.unread_count}
                  </Text>
                </View>
              ) : null}
            </View>
          </View>
        </View>
      </BentoCard>
    );
  };

  const listHeader = (
    <View style={styles.headerContainer}>
      <View style={styles.topRow}>
        <View style={styles.titleCluster}>
          <Text style={[styles.screenTitle, { color: palette.text }]}>消息</Text>
          {wsState === 'reconnecting' ? (
            <View style={[styles.statusChip, { backgroundColor: palette.warningSoft }]}>
              <Text style={[styles.statusChipText, { color: palette.warning }]}>重连中…</Text>
            </View>
          ) : null}
        </View>

        <JellyPressable
          compact
          onPress={() => router.push('/assistant/new')}
        >
          <LiquidGlassSurface
            variant="chip"
            radius={Radii.pill}
            contentStyle={styles.addBtnInner}
          >
            <AppIcon name="plus" size={20} color={palette.accent} />
          </LiquidGlassSurface>
        </JellyPressable>
      </View>

      <LiquidGlassSurface
        variant="chip"
        radius={Radii.pill}
        contentStyle={styles.searchInner}
      >
        <AppIcon name="search" size={17} color={palette.textTertiary} />
        <TextInput
          placeholder="搜索联系人或消息"
          placeholderTextColor={palette.textTertiary}
          value={query}
          onChangeText={setQuery}
          style={[styles.searchInput, { color: palette.text }]}
        />
        {query ? (
          <JellyPressable compact onPress={() => setQuery('')}>
            <AppIcon name="close" size={16} color={palette.textTertiary} />
          </JellyPressable>
        ) : null}
      </LiquidGlassSurface>

      {pinnedList.length > 0 ? (
        <ScrollView
          horizontal
          showsHorizontalScrollIndicator={false}
          contentContainerStyle={styles.pinnedStrip}
        >
          {pinnedList.map((item) => {
            const busy = Boolean(
              formatAssistantLiveStatus(item.status, activeRuns[item.id]?.toolName),
            );
            return (
              <JellyPressable
                key={item.id}
                onPress={() => router.push({ pathname: '/chat/[id]', params: { id: item.id } })}
                onLongPress={() => setMenuTarget(item)}
              >
                <LiquidGlassSurface
                  variant="bento"
                  radius={22}
                  contentStyle={styles.pinnedTile}
                >
                  <View style={styles.pinnedAvatarWrap}>
                    <AvatarBadge
                      name={item.name}
                      seed={item.id}
                      size={48}
                      online={busy}
                      dotColor={palette.accent}
                    />
                    {item.unread_count > 0 ? (
                      <View style={[styles.pinnedBadge, { backgroundColor: palette.danger }]}>
                        <Text style={styles.pinnedBadgeText}>
                          {item.unread_count > 9 ? '9+' : item.unread_count}
                        </Text>
                      </View>
                    ) : null}
                  </View>
                  <Text
                    numberOfLines={1}
                    style={[styles.pinnedName, { color: palette.text }]}
                  >
                    {item.name}
                  </Text>
                </LiquidGlassSurface>
              </JellyPressable>
            );
          })}
        </ScrollView>
      ) : null}
    </View>
  );

  return (
    <View style={styles.container}>
      <FlatList
        data={visibleList}
        keyExtractor={(item) => item.id}
        renderItem={renderRow}
        ListHeaderComponent={listHeader}
        contentContainerStyle={{
          paddingTop: insets.top + 12,
          paddingHorizontal: 16,
          paddingBottom: insets.bottom + DOCK_RESERVED_HEIGHT + 24,
          flexGrow: 1,
        }}
        refreshControl={
          <RefreshControl
            refreshing={bootstrapping}
            onRefresh={() => void refreshBootstrap()}
            tintColor={palette.accent}
          />
        }
        ListEmptyComponent={
          !bootstrapping ? (
            <BentoCard padding={28} style={styles.emptyCard}>
              <View style={styles.emptyContent}>
                <View style={[styles.emptyIconBox, { backgroundColor: palette.accentSoft }]}>
                  <AppIcon name="chat-filled" size={28} color={palette.accent} />
                </View>
                <Text style={[styles.emptyTitle, { color: palette.text }]}>还没有对话</Text>
                <View style={styles.emptyActions}>
                  <JellyPressable onPress={() => router.replace('/(tabs)/explore')}>
                    <View style={[styles.emptyPrimaryBtn, { backgroundColor: palette.accent }]}>
                      <Text style={styles.emptyPrimaryText}>去发现助手</Text>
                    </View>
                  </JellyPressable>
                  <JellyPressable onPress={() => router.push('/assistant/new')}>
                    <View style={[styles.emptySecondaryBtn, { backgroundColor: palette.divider }]}>
                      <Text style={[styles.emptySecondaryText, { color: palette.text }]}>
                        自定义创建
                      </Text>
                    </View>
                  </JellyPressable>
                </View>
              </View>
            </BentoCard>
          ) : undefined
        }
      />

      <GlassModal
        visible={menuTarget !== null}
        onClose={() => setMenuTarget(null)}
        position="bottom"
      >
        {menuTarget ? (
          <View style={styles.sheetList}>
            <Text style={[styles.sheetTitle, { color: palette.text }]}>{menuTarget.name}</Text>

            <JellyPressable onPress={() => void handleTogglePin(menuTarget)}>
              <View style={[styles.sheetRow, { backgroundColor: palette.divider }]}>
                <AppIcon
                  name={menuTarget.pinned ? 'pin-filled' : 'pin'}
                  size={18}
                  color={palette.accent}
                />
                <Text style={[styles.sheetRowText, { color: palette.text }]}>
                  {menuTarget.pinned ? '取消置顶' : '置顶聊天'}
                </Text>
              </View>
            </JellyPressable>

            <JellyPressable
              onPress={() => {
                const id = menuTarget.id;
                setMenuTarget(null);
                router.push({ pathname: '/assistant/[id]', params: { id } });
              }}
            >
              <View style={[styles.sheetRow, { backgroundColor: palette.divider }]}>
                <AppIcon name="person" size={18} color={palette.text} />
                <Text style={[styles.sheetRowText, { color: palette.text }]}>助手资料</Text>
              </View>
            </JellyPressable>

            <JellyPressable
              onPress={() => {
                const target = menuTarget;
                setMenuTarget(null);
                setDeleteTarget(target);
              }}
            >
              <View style={[styles.sheetRow, { backgroundColor: palette.dangerSoft }]}>
                <AppIcon name="trash" size={18} color={palette.danger} />
                <Text style={[styles.sheetRowText, { color: palette.danger }]}>删除助手</Text>
              </View>
            </JellyPressable>
          </View>
        ) : null}
      </GlassModal>

      <GlassConfirmModal
        visible={deleteTarget !== null}
        title={deleteTarget ? `删除 ${deleteTarget.name}` : '删除助手'}
        message="删除后该助手及全部聊天记录与定时任务将被移除且无法恢复。"
        confirmText="删除"
        loading={deleting}
        onConfirm={() => void handleConfirmDelete()}
        onCancel={() => setDeleteTarget(null)}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1 },
  headerContainer: {
    marginBottom: 14,
    gap: 12,
  },
  topRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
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
  statusChip: {
    paddingHorizontal: 10,
    paddingVertical: 4,
    borderRadius: Radii.pill,
  },
  statusChipText: {
    fontSize: 12,
    fontWeight: '600',
  },
  addBtnInner: {
    width: 40,
    height: 40,
    alignItems: 'center',
    justifyContent: 'center',
  },
  searchInner: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    paddingHorizontal: 14,
    height: 42,
  },
  searchInput: {
    flex: 1,
    fontSize: 15,
    paddingVertical: 0,
  },
  pinnedStrip: {
    gap: 10,
    paddingVertical: 2,
  },
  pinnedTile: {
    width: 82,
    paddingVertical: 12,
    paddingHorizontal: 8,
    alignItems: 'center',
    gap: 8,
  },
  pinnedAvatarWrap: {
    position: 'relative',
  },
  pinnedBadge: {
    position: 'absolute',
    top: -3,
    right: -5,
    minWidth: 18,
    height: 18,
    borderRadius: 9,
    paddingHorizontal: 4,
    alignItems: 'center',
    justifyContent: 'center',
  },
  pinnedBadgeText: {
    color: '#FFFFFF',
    fontSize: 10,
    fontWeight: '700',
    ...Typography.tabular,
  },
  pinnedName: {
    fontSize: 12,
    fontWeight: '600',
  },
  chatCard: {
    marginBottom: 10,
  },
  chatRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  chatMeta: {
    flex: 1,
    gap: 5,
  },
  chatTopLine: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 8,
  },
  nameRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 4,
    flex: 1,
  },
  chatName: {
    fontSize: 16,
    fontWeight: '600',
    flexShrink: 1,
  },
  chatTime: {
    fontSize: 12,
    ...Typography.tabular,
  },
  chatBottomLine: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: 8,
  },
  chatPreview: {
    flex: 1,
    fontSize: 14,
  },
  unreadPill: {
    minWidth: 22,
    height: 22,
    borderRadius: 11,
    paddingHorizontal: 6,
    alignItems: 'center',
    justifyContent: 'center',
  },
  unreadText: {
    color: '#FFFFFF',
    fontSize: 12,
    fontWeight: '700',
    ...Typography.tabular,
  },
  emptyCard: {
    marginTop: 24,
  },
  emptyContent: {
    alignItems: 'center',
    gap: 14,
  },
  emptyIconBox: {
    width: 58,
    height: 58,
    borderRadius: 20,
    alignItems: 'center',
    justifyContent: 'center',
  },
  emptyTitle: {
    fontSize: 17,
    fontWeight: '700',
  },
  emptyActions: {
    flexDirection: 'row',
    gap: 10,
    marginTop: 4,
  },
  emptyPrimaryBtn: {
    height: 42,
    paddingHorizontal: 18,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  emptyPrimaryText: {
    color: '#FFFFFF',
    fontSize: 14,
    fontWeight: '600',
  },
  emptySecondaryBtn: {
    height: 42,
    paddingHorizontal: 18,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  emptySecondaryText: {
    fontSize: 14,
    fontWeight: '600',
  },
  sheetList: {
    gap: 10,
  },
  sheetTitle: {
    fontSize: 16,
    fontWeight: '700',
    textAlign: 'center',
    marginBottom: 4,
  },
  sheetRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    paddingHorizontal: 16,
    height: 48,
    borderRadius: 16,
  },
  sheetRowText: {
    fontSize: 15,
    fontWeight: '600',
  },
});
