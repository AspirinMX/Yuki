import { LinearGradient } from 'expo-linear-gradient';
import { useRouter } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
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
import { GlassInput } from '@/components/ui/glass-input';
import { ApiError } from '@/lib/api/client';
import { dotApi } from '@/lib/api/dot';
import type { MCPServer, ToolSpec } from '@/lib/types/api';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii } from '@/theme/tokens';

function slugifyServerName(name: string): string {
  return name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '');
}

export default function MCPServersScreen() {
  const { palette } = useAppTheme();
  const insets = useSafeAreaInsets();
  const router = useRouter();

  const [servers, setServers] = useState<MCPServer[]>([]);
  const [mcpTools, setMcpTools] = useState<ToolSpec[]>([]);
  const [loading, setLoading] = useState(true);

  const [editorOpen, setEditorOpen] = useState(false);
  const [editing, setEditing] = useState<MCPServer | null>(null);
  const [name, setName] = useState('');
  const [endpoint, setEndpoint] = useState('');
  const [bearerToken, setBearerToken] = useState('');
  const [customHeaderKey, setCustomHeaderKey] = useState('');
  const [customHeaderVal, setCustomHeaderVal] = useState('');
  const [formError, setFormError] = useState('');
  const [saving, setSaving] = useState(false);

  const [deleteTarget, setDeleteTarget] = useState<MCPServer | null>(null);
  const [deleting, setDeleting] = useState(false);

  const loadData = useCallback(async () => {
    try {
      const [srvRes, toolRes] = await Promise.all([
        dotApi.listMCPServers(),
        dotApi.listTools().catch(() => ({ items: [] })),
      ]);
      setServers(srvRes.items ?? []);
      setMcpTools((toolRes.items ?? []).filter((t) => t.source === 'mcp'));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  const openCreate = () => {
    setEditing(null);
    setName('');
    setEndpoint('');
    setBearerToken('');
    setCustomHeaderKey('');
    setCustomHeaderVal('');
    setFormError('');
    setEditorOpen(true);
  };

  const openEdit = (srv: MCPServer) => {
    setEditing(srv);
    setName(srv.name);
    setEndpoint(srv.endpoint_or_cmd);
    setBearerToken('');
    setCustomHeaderKey('');
    setCustomHeaderVal('');
    setFormError('');
    setEditorOpen(true);
  };

  const handleToggleEnabled = async (srv: MCPServer, next: boolean) => {
    setServers((prev) => prev.map((s) => (s.id === srv.id ? { ...s, enabled: next } : s)));
    try {
      await dotApi.updateMCPServer(srv.id, { enabled: next });
      const toolRes = await dotApi.listTools().catch(() => ({ items: [] }));
      setMcpTools((toolRes.items ?? []).filter((t) => t.source === 'mcp'));
    } catch {
      setServers((prev) => prev.map((s) => (s.id === srv.id ? { ...s, enabled: !next } : s)));
    }
  };

  const handleSave = async () => {
    if (!name.trim() || !endpoint.trim()) {
      setFormError('请填写扩展名称和服务地址');
      return;
    }
    const trimmedUrl = endpoint.trim();
    if (!trimmedUrl.startsWith('http://') && !trimmedUrl.startsWith('https://')) {
      setFormError('服务地址需以 http:// 或 https:// 开头');
      return;
    }

    const headers: Record<string, string> = {};
    if (bearerToken.trim()) {
      headers.Authorization = bearerToken.trim().startsWith('Bearer ')
        ? bearerToken.trim()
        : `Bearer ${bearerToken.trim()}`;
    }
    if (customHeaderKey.trim() && customHeaderVal.trim()) {
      headers[customHeaderKey.trim()] = customHeaderVal.trim();
    }

    setFormError('');
    setSaving(true);
    try {
      if (editing) {
        await dotApi.updateMCPServer(editing.id, {
          name: name.trim(),
          endpoint_or_cmd: trimmedUrl,
          headers: Object.keys(headers).length > 0 ? headers : undefined,
        });
      } else {
        await dotApi.createMCPServer({
          name: name.trim(),
          transport: 'http',
          endpoint_or_cmd: trimmedUrl,
          headers: Object.keys(headers).length > 0 ? headers : undefined,
          enabled: true,
        });
      }
      setEditorOpen(false);
      await loadData();
    } catch (err) {
      setFormError(err instanceof ApiError ? err.message : '保存失败，请检查地址后重试');
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      await dotApi.deleteMCPServer(deleteTarget.id);
      setServers((prev) => prev.filter((s) => s.id !== deleteTarget.id));
      setDeleteTarget(null);
    } finally {
      setDeleting(false);
    }
  };

  const toolsForServer = (srv: MCPServer): string[] => {
    const prefix = `mcp_${slugifyServerName(srv.name)}_`;
    return mcpTools
      .filter((t) => t.name.startsWith(prefix))
      .map((t) => t.name.slice(prefix.length));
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
        <Text style={[styles.titlePillText, { color: palette.text }]}>自定义 MCP</Text>
      </LiquidGlassSurface>

      <JellyPressable compact onPress={openCreate}>
        <LiquidGlassSurface
          variant="island"
          radius={Radii.pill}
          floating
          contentStyle={styles.navCircle}
        >
          <AppIcon name="plus" size={20} color={palette.accent} />
        </LiquidGlassSurface>
      </JellyPressable>
    </View>
  );

  return (
    <GlassStage overlay={topOverlay}>
      <ScrollView
        contentContainerStyle={{
          paddingTop: insets.top + 68,
          paddingHorizontal: 16,
          paddingBottom: insets.bottom + 36,
          gap: 12,
        }}
      >
        {loading ? (
          <View style={styles.centerPad}>
            <ActivityIndicator size="small" color={palette.accent} />
          </View>
        ) : servers.length === 0 ? (
          <BentoCard padding={28}>
            <View style={styles.emptyBox}>
              <View style={[styles.emptyIcon, { backgroundColor: palette.purpleSoft }]}>
                <AppIcon name="extension" size={26} color={palette.purple} />
              </View>
              <Text style={[styles.emptyTitle, { color: palette.text }]}>还没有 MCP 扩展</Text>
              <JellyPressable onPress={openCreate}>
                <View style={[styles.emptyBtn, { backgroundColor: palette.accent }]}>
                  <Text style={styles.emptyBtnText}>添加 MCP 扩展</Text>
                </View>
              </JellyPressable>
            </View>
          </BentoCard>
        ) : (
          servers.map((srv) => {
            const discovered = toolsForServer(srv);
            return (
              <BentoCard key={srv.id} padding={16} onPress={() => openEdit(srv)}>
                <View style={styles.cardTop}>
                  <View style={[styles.srvIcon, { backgroundColor: palette.purpleSoft }]}>
                    <AppIcon name="extension" size={20} color={palette.purple} />
                  </View>
                  <View style={styles.srvMeta}>
                    <View style={styles.nameLine}>
                      <Text numberOfLines={1} style={[styles.srvName, { color: palette.text }]}>
                        {srv.name}
                      </Text>
                      {srv.has_auth ? (
                        <View style={[styles.authTag, { backgroundColor: palette.successSoft }]}>
                          <AppIcon name="lock" size={11} color={palette.success} />
                          <Text style={[styles.authTagText, { color: palette.success }]}>已授权</Text>
                        </View>
                      ) : null}
                    </View>
                    <Text
                      numberOfLines={1}
                      style={[styles.srvUrl, { color: palette.textSecondary }]}
                    >
                      {srv.endpoint_or_cmd}
                    </Text>
                  </View>
                  <Switch
                    value={srv.enabled}
                    onValueChange={(val) => void handleToggleEnabled(srv, val)}
                    trackColor={{ false: palette.divider, true: palette.success }}
                    thumbColor="#FFFFFF"
                  />
                </View>

                {discovered.length > 0 ? (
                  <View style={styles.toolsWrap}>
                    {discovered.slice(0, 6).map((t) => (
                      <View
                        key={t}
                        style={[styles.toolChip, { backgroundColor: palette.divider }]}
                      >
                        <Text style={[styles.toolChipText, { color: palette.textSecondary }]}>
                          {t}
                        </Text>
                      </View>
                    ))}
                  </View>
                ) : null}

                <View style={styles.cardActions}>
                  <JellyPressable compact onPress={() => openEdit(srv)} hitSlop={8}>
                    <Text style={[styles.editLink, { color: palette.accent }]}>编辑</Text>
                  </JellyPressable>
                  <JellyPressable compact onPress={() => setDeleteTarget(srv)} hitSlop={8}>
                    <AppIcon name="trash" size={17} color={palette.textTertiary} />
                  </JellyPressable>
                </View>
              </BentoCard>
            );
          })
        )}
      </ScrollView>

      <GlassModal
        visible={editorOpen}
        onClose={() => setEditorOpen(false)}
        position="bottom"
      >
        <ScrollView style={styles.modalScroll} contentContainerStyle={styles.modalStack}>
          <Text style={[styles.modalTitle, { color: palette.text }]}>
            {editing ? '编辑 MCP 扩展' : '添加 MCP 扩展'}
          </Text>

          <GlassInput
            label="名称"
            placeholder="如 Notion、个人日历"
            value={name}
            onChangeText={setName}
          />

          <GlassInput
            label="服务地址"
            placeholder="https://example.com/mcp"
            autoCapitalize="none"
            autoCorrect={false}
            keyboardType="url"
            value={endpoint}
            onChangeText={setEndpoint}
          />

          <GlassInput
            label="访问令牌"
            placeholder={editing?.has_auth ? '留空保持原有密钥' : '选填，将加密保存'}
            secureTextEntry
            autoCapitalize="none"
            value={bearerToken}
            onChangeText={setBearerToken}
          />

          <View style={styles.customHeaderRow}>
            <View style={styles.flexOne}>
              <GlassInput
                label="自定义请求头"
                placeholder="如 X-API-Key"
                autoCapitalize="none"
                value={customHeaderKey}
                onChangeText={setCustomHeaderKey}
              />
            </View>
            <View style={styles.flexOne}>
              <GlassInput
                label="值"
                placeholder="选填"
                secureTextEntry
                autoCapitalize="none"
                value={customHeaderVal}
                onChangeText={setCustomHeaderVal}
              />
            </View>
          </View>

          {formError ? (
            <Text style={[styles.errorText, { color: palette.danger }]}>{formError}</Text>
          ) : null}

          <JellyPressable onPress={() => void handleSave()} disabled={saving} haptic="medium">
            <LinearGradient
              colors={[palette.accentGradient[0], palette.accentGradient[1]]}
              start={{ x: 0, y: 0 }}
              end={{ x: 1, y: 0 }}
              style={styles.saveBtn}
            >
              <Text style={styles.saveBtnText}>{saving ? '保存中…' : '保存'}</Text>
            </LinearGradient>
          </JellyPressable>
        </ScrollView>
      </GlassModal>

      <GlassConfirmModal
        visible={deleteTarget !== null}
        title={deleteTarget ? `删除「${deleteTarget.name}」` : '删除 MCP 扩展'}
        message="删除后已绑定该扩展的助手将无法再调用它的能力。"
        confirmText="删除"
        loading={deleting}
        onConfirm={() => void handleDelete()}
        onCancel={() => setDeleteTarget(null)}
      />
    </GlassStage>
  );
}

const styles = StyleSheet.create({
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
  centerPad: {
    paddingVertical: 64,
    alignItems: 'center',
  },
  emptyBox: {
    alignItems: 'center',
    gap: 12,
  },
  emptyIcon: {
    width: 54,
    height: 54,
    borderRadius: 18,
    alignItems: 'center',
    justifyContent: 'center',
  },
  emptyTitle: {
    fontSize: 16,
    fontWeight: '700',
  },
  emptyBtn: {
    height: 42,
    paddingHorizontal: 20,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
    marginTop: 4,
  },
  emptyBtnText: {
    color: '#FFFFFF',
    fontSize: 14,
    fontWeight: '600',
  },
  cardTop: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  srvIcon: {
    width: 42,
    height: 42,
    borderRadius: Radii.inner,
    alignItems: 'center',
    justifyContent: 'center',
  },
  srvMeta: {
    flex: 1,
    gap: 3,
  },
  nameLine: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
  },
  srvName: {
    fontSize: 16,
    fontWeight: '700',
    flexShrink: 1,
  },
  authTag: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 3,
    paddingHorizontal: 7,
    paddingVertical: 2,
    borderRadius: Radii.pill,
  },
  authTagText: {
    fontSize: 10.5,
    fontWeight: '700',
  },
  srvUrl: {
    fontSize: 12.5,
  },
  toolsWrap: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    gap: 6,
    marginTop: 12,
  },
  toolChip: {
    paddingHorizontal: 9,
    paddingVertical: 4,
    borderRadius: Radii.pill,
  },
  toolChipText: {
    fontSize: 11.5,
    fontWeight: '500',
  },
  cardActions: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'flex-end',
    gap: 16,
    marginTop: 12,
  },
  editLink: {
    fontSize: 13.5,
    fontWeight: '600',
  },
  modalScroll: {
    maxHeight: 540,
  },
  modalStack: {
    gap: 12,
  },
  modalTitle: {
    fontSize: 18,
    fontWeight: '700',
    textAlign: 'center',
  },
  customHeaderRow: {
    flexDirection: 'row',
    gap: 10,
  },
  flexOne: { flex: 1 },
  errorText: {
    fontSize: 13,
    textAlign: 'center',
  },
  saveBtn: {
    height: 48,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
    marginTop: 4,
  },
  saveBtnText: {
    color: '#FFFFFF',
    fontSize: 15.5,
    fontWeight: '700',
  },
});
