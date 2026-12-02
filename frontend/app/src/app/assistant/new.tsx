import { useRouter } from 'expo-router';
import { useEffect, useState } from 'react';
import {
  KeyboardAvoidingView,
  Platform,
  ScrollView,
  StyleSheet,
  Switch,
  Text,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { BentoCard } from '@/components/glass/bento-card';
import { GlassStage } from '@/components/glass/glass-stage';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { AppIcon } from '@/components/ui/app-icon';
import { GroupedInputRow, SegmentedPills } from '@/components/ui/glass-input';
import { ApiError } from '@/lib/api/client';
import { dotApi } from '@/lib/api/dot';
import {
  THINKING_STYLE_OPTIONS,
  thinkingStyleToEffort,
  type ThinkingStyle,
} from '@/lib/formatters/chat';
import type { MCPServer } from '@/lib/types/api';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { concentric, Radii } from '@/theme/tokens';

const CARD_PAD = 14;
const CARD_INNER_RADIUS = concentric(Radii.card, CARD_PAD);

export default function NewAssistantScreen() {
  const { palette } = useAppTheme();
  const insets = useSafeAreaInsets();
  const router = useRouter();
  const { upsertAssistantLocal } = useChat();

  const [name, setName] = useState('');
  const [bio, setBio] = useState('');
  const [prompt, setPrompt] = useState('');
  const [thinking, setThinking] = useState<ThinkingStyle>('balanced');
  const [webSearch, setWebSearch] = useState(true);
  const [mcpServers, setMcpServers] = useState<MCPServer[]>([]);
  const [selectedMcpIds, setSelectedMcpIds] = useState<string[]>([]);
  const [errorMsg, setErrorMsg] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    dotApi
      .listMCPServers()
      .then((res) => setMcpServers((res.items ?? []).filter((s) => s.enabled)))
      .catch(() => undefined);
  }, []);

  const toggleMcp = (id: string) => {
    setSelectedMcpIds((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  };

  const handleCreate = async () => {
    if (!name.trim()) {
      setErrorMsg('请给助手起个名字');
      return;
    }
    setErrorMsg('');
    setSaving(true);
    try {
      const created = await dotApi.createAssistant({
        name: name.trim(),
        bio: bio.trim(),
        system_prompt: prompt.trim() || undefined,
        model_config: {
          reasoning_effort: thinkingStyleToEffort(thinking),
        },
        tool_config: {
          tavily_enabled: webSearch,
          mcp_ids: selectedMcpIds,
          review_policy: 'default',
        },
      });
      upsertAssistantLocal(created);
      router.replace({ pathname: '/chat/[id]', params: { id: created.id } });
    } catch (err) {
      setErrorMsg(err instanceof ApiError ? err.message : '创建失败，请稍后重试');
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
          <AppIcon name="close" size={20} color={palette.text} />
        </LiquidGlassSurface>
      </JellyPressable>

      <LiquidGlassSurface
        variant="island"
        radius={Radii.pill}
        floating
        contentStyle={styles.titlePill}
      >
        <Text style={[styles.titlePillText, { color: palette.text }]}>创建助手</Text>
      </LiquidGlassSurface>

      <View style={styles.navPlaceholder} />
    </View>
  );

  return (
    <GlassStage overlay={topOverlay}>
      <KeyboardAvoidingView
        behavior={Platform.OS === 'ios' ? 'padding' : 'height'}
        style={styles.flex}
      >
        <ScrollView
          keyboardShouldPersistTaps="handled"
          contentContainerStyle={{
            paddingTop: insets.top + 68,
            paddingHorizontal: 16,
            paddingBottom: insets.bottom + 36,
            gap: 14,
          }}
        >
          <BentoCard padding={0} radius={Radii.card}>
            <GroupedInputRow
              label="名字"
              placeholder="如 晨间播报员、旅行搭子"
              value={name}
              onChangeText={setName}
            />
            <GroupedInputRow
              label="简介"
              placeholder="一句话介绍 TA 的专长"
              value={bio}
              onChangeText={setBio}
            />
            <GroupedInputRow
              label="性格与设定"
              placeholder="描述你希望 TA 的说话风格与擅长方向"
              multiline
              value={prompt}
              onChangeText={setPrompt}
              isLast
            />
          </BentoCard>

          <BentoCard padding={CARD_PAD} contentStyle={styles.cardStack}>
            <View style={styles.rowBetween}>
              <Text style={[styles.rowLabel, { color: palette.text }]}>联网搜索</Text>
              <Switch
                value={webSearch}
                onValueChange={setWebSearch}
                trackColor={{ false: palette.fillSubtle, true: palette.success }}
                thumbColor="#FFFFFF"
              />
            </View>

            <View style={[styles.inlineSep, { backgroundColor: palette.divider }]} />

            <View style={styles.styleBlock}>
              <Text style={[styles.subLabel, { color: palette.textSecondary }]}>思考风格</Text>
              <SegmentedPills
                options={THINKING_STYLE_OPTIONS}
                value={thinking}
                onChange={setThinking}
                outerRadius={CARD_INNER_RADIUS}
              />
            </View>
          </BentoCard>

          {mcpServers.length > 0 ? (
            <View style={styles.sectionGroup}>
              <Text style={[styles.sectionHeader, { color: palette.textSecondary }]}>
                启用 MCP 扩展
              </Text>
              <BentoCard padding={0} radius={Radii.card}>
                {mcpServers.map((srv, idx) => {
                  const selected = selectedMcpIds.includes(srv.id);
                  const isLast = idx === mcpServers.length - 1;
                  return (
                    <View key={srv.id}>
                      <JellyPressable onPress={() => toggleMcp(srv.id)}>
                        <View style={styles.mcpRow}>
                          <AppIcon
                            name="extension"
                            size={18}
                            color={selected ? palette.accent : palette.textSecondary}
                          />
                          <Text
                            numberOfLines={1}
                            style={[styles.mcpRowText, { color: palette.text }]}
                          >
                            {srv.name}
                          </Text>
                          {selected ? (
                            <AppIcon name="check" size={18} color={palette.accent} />
                          ) : null}
                        </View>
                      </JellyPressable>
                      {!isLast ? (
                        <View
                          style={[styles.mcpDivider, { backgroundColor: palette.divider }]}
                        />
                      ) : null}
                    </View>
                  );
                })}
              </BentoCard>
            </View>
          ) : null}

          {errorMsg ? (
            <Text style={[styles.errorText, { color: palette.danger }]}>{errorMsg}</Text>
          ) : null}

          <JellyPressable
            onPress={() => void handleCreate()}
            disabled={saving}
            haptic="medium"
            style={styles.submitWrap}
          >
            <View style={[styles.submitBtn, { backgroundColor: palette.accent }]}>
              <Text style={styles.submitText}>{saving ? '创建中…' : '创建并开始聊天'}</Text>
            </View>
          </JellyPressable>
        </ScrollView>
      </KeyboardAvoidingView>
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
  navPlaceholder: {
    width: 44,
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
  cardStack: {
    gap: 12,
  },
  rowBetween: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
  },
  rowLabel: {
    fontSize: 15.5,
    fontWeight: '600',
  },
  inlineSep: {
    height: StyleSheet.hairlineWidth,
  },
  subLabel: {
    fontSize: 12.5,
    fontWeight: '600',
    marginBottom: 8,
  },
  styleBlock: {
    gap: 0,
  },
  sectionGroup: {
    gap: 8,
  },
  sectionHeader: {
    fontSize: 13,
    fontWeight: '600',
    marginLeft: 12,
  },
  mcpRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    paddingHorizontal: 16,
    height: 50,
  },
  mcpRowText: {
    flex: 1,
    fontSize: 15.5,
    fontWeight: '500',
  },
  mcpDivider: {
    height: StyleSheet.hairlineWidth,
    marginLeft: 46,
  },
  errorText: {
    fontSize: 13,
    textAlign: 'center',
  },
  submitWrap: {
    marginTop: 4,
  },
  submitBtn: {
    height: 50,
    borderRadius: Radii.control,
    alignItems: 'center',
    justifyContent: 'center',
  },
  submitText: {
    color: '#FFFFFF',
    fontSize: 16,
    fontWeight: '600',
  },
});
