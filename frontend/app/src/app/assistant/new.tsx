import { useRouter } from 'expo-router';
import { useEffect, useState } from 'react';
import {
  ActivityIndicator,
  ScrollView,
  StyleSheet,
  Switch,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { BentoCard } from '@/components/glass/bento-card';
import { GlassStage } from '@/components/glass/glass-stage';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { AppIcon } from '@/components/ui/app-icon';
import { AppText as Text } from '@/components/ui/app-text';
import { AvatarBadge } from '@/components/ui/avatar-badge';
import { GroupedInputRow, SegmentedPills } from '@/components/ui/glass-input';
import { ImeAwareView } from '@/components/ui/ime-provider';
import { ApiError } from '@/lib/api/client';
import { dotApi } from '@/lib/api/dot';
import {
  THINKING_STYLE_OPTIONS,
  thinkingStyleToEffort,
  type ThinkingStyle,
} from '@/lib/formatters/chat';
import { hapticToggle } from '@/lib/haptics';
import type { AssistantTemplate, MCPServer } from '@/lib/types/api';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { concentric, Radii } from '@/theme/tokens';

const CARD_PAD = 14;
const CARD_INNER_RADIUS = concentric(Radii.card, CARD_PAD);

interface PersonaStarter {
  id: string;
  label: string;
  name: string;
  bio: string;
  prompt: string;
  webSearch: boolean;
  thinking: ThinkingStyle;
}

const PERSONA_STARTERS: readonly PersonaStarter[] = [
  {
    id: 'general',
    label: '全能搭子',
    name: '效率搭子',
    bio: '处理日程、查资料、帮你想清楚每件事',
    prompt: '你是一个干练、温暖的私人效率助手，回复简短自然，善于把复杂问题拆解成可执行步骤。',
    webSearch: true,
    thinking: 'balanced',
  },
  {
    id: 'briefing',
    label: '每日早报官',
    name: '早报官',
    bio: '紧盯科技与行业动态，每天提炼精华',
    prompt: '你是用户的专属资讯编辑，擅长联网搜集当天重要新闻并分条给出清晰结论与来源。',
    webSearch: true,
    thinking: 'fast',
  },
  {
    id: 'english',
    label: '口语陪练',
    name: 'Alex',
    bio: '地道日常英文聊天与表达润色',
    prompt: 'You are a friendly native English conversation partner. Keep replies conversational and gently suggest more natural phrasing when helpful.',
    webSearch: false,
    thinking: 'fast',
  },
  {
    id: 'coder',
    label: '代码伙伴',
    name: '架构师',
    bio: '系统设计、排错与代码评审',
    prompt: '你是一位务实的资深软件工程师，回答直击本质，优先给出清晰思路与可落地的简洁方案。',
    webSearch: true,
    thinking: 'deep',
  },
];

export default function NewAssistantScreen() {
  const { palette } = useAppTheme();
  const insets = useSafeAreaInsets();
  const router = useRouter();
  const { upsertAssistantLocal } = useChat();

  const [templates, setTemplates] = useState<AssistantTemplate[]>([]);
  const [creatingTplId, setCreatingTplId] = useState<string | null>(null);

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
    Promise.all([
      dotApi.listTemplates().catch(() => ({ items: [] })),
      dotApi.listMCPServers().catch(() => ({ items: [] })),
    ]).then(([tplRes, mcpRes]) => {
      const sorted = [...(tplRes.items ?? [])].sort((a, b) => a.sort_order - b.sort_order);
      setTemplates(sorted);
      setMcpServers((mcpRes.items ?? []).filter((s) => s.enabled));
    });
  }, []);

  const applyStarter = (starter: PersonaStarter) => {
    setName(starter.name);
    setBio(starter.bio);
    setPrompt(starter.prompt);
    setWebSearch(starter.webSearch);
    setThinking(starter.thinking);
    setErrorMsg('');
  };

  const handleQuickCreateTemplate = async (tpl: AssistantTemplate) => {
    if (creatingTplId) return;
    setCreatingTplId(tpl.id);
    try {
      const created = await dotApi.createAssistant({ template_id: tpl.id });
      upsertAssistantLocal(created);
      router.replace({ pathname: '/chat/[id]', params: { id: created.id } });
    } catch (err) {
      setErrorMsg(err instanceof ApiError ? err.message : '添加失败，请稍后重试');
    } finally {
      setCreatingTplId(null);
    }
  };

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
        <Text style={[styles.titlePillText, { color: palette.text }]}>新建助手</Text>
      </LiquidGlassSurface>

      <View style={styles.navPlaceholder} />
    </View>
  );

  return (
    <GlassStage overlay={topOverlay}>
      <ImeAwareView style={styles.flex}>
        <ScrollView
          keyboardShouldPersistTaps="handled"
          contentContainerStyle={{
            paddingTop: insets.top + 68,
            paddingHorizontal: 16,
            paddingBottom: insets.bottom + 36,
            gap: 14,
          }}
        >
          {/* 若管理后台配置了精选模板，置于顶部一键添加 */}
          {templates.length > 0 ? (
            <View style={styles.sectionGroup}>
              <Text style={[styles.sectionHeader, { color: palette.textSecondary }]}>
                精选模板
              </Text>
              <ScrollView
                horizontal
                showsHorizontalScrollIndicator={false}
                contentContainerStyle={styles.templateStrip}
              >
                {templates.map((tpl) => {
                  const busy = creatingTplId === tpl.id;
                  return (
                    <BentoCard
                      key={tpl.id}
                      padding={14}
                      radius={22}
                      style={styles.templateCard}
                      contentStyle={styles.templateInner}
                      onPress={() => void handleQuickCreateTemplate(tpl)}
                    >
                      <View style={styles.templateTop}>
                        <AvatarBadge
                          name={tpl.name}
                          seed={tpl.id}
                          imageUrl={tpl.avatar_url || null}
                          size={42}
                        />
                        {busy ? (
                          <ActivityIndicator size="small" color={palette.accent} />
                        ) : (
                          <AppIcon name="plus" size={18} color={palette.accent} />
                        )}
                      </View>
                      <Text numberOfLines={1} style={[styles.tplName, { color: palette.text }]}>
                        {tpl.name}
                      </Text>
                      <Text
                        numberOfLines={2}
                        style={[styles.tplBio, { color: palette.textSecondary }]}
                      >
                        {tpl.bio || '轻点即刻开始聊天'}
                      </Text>
                    </BentoCard>
                  );
                })}
              </ScrollView>
            </View>
          ) : null}

          {/* 快捷人设灵感（一键填入，随时可改） */}
          <View style={styles.sectionGroup}>
            <Text style={[styles.sectionHeader, { color: palette.textSecondary }]}>
              快捷灵感
            </Text>
            <ScrollView
              horizontal
              showsHorizontalScrollIndicator={false}
              contentContainerStyle={styles.starterStrip}
            >
              {PERSONA_STARTERS.map((starter) => {
                const active = name === starter.name;
                return (
                  <JellyPressable
                    key={starter.id}
                    compact
                    onPress={() => applyStarter(starter)}
                  >
                    <View
                      key={active ? 'on' : 'off'}
                      style={[
                        styles.starterChip,
                        {
                          backgroundColor: active ? palette.accent : palette.cardSurface,
                        },
                      ]}
                    >
                      <Text
                        style={[
                          styles.starterChipText,
                          { color: active ? '#FFFFFF' : palette.text },
                        ]}
                      >
                        {starter.label}
                      </Text>
                    </View>
                  </JellyPressable>
                );
              })}
            </ScrollView>
          </View>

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
                onValueChange={(val) => {
                  hapticToggle(val);
                  setWebSearch(val);
                }}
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
      </ImeAwareView>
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
  sectionGroup: {
    gap: 8,
  },
  sectionHeader: {
    fontSize: 13,
    fontWeight: '600',
    marginLeft: 12,
  },
  templateStrip: {
    gap: 10,
  },
  templateCard: {
    width: 158,
  },
  templateInner: {
    minHeight: 132,
    justifyContent: 'space-between',
    gap: 6,
  },
  templateTop: {
    flexDirection: 'row',
    alignItems: 'flex-start',
    justifyContent: 'space-between',
  },
  tplName: {
    fontSize: 15,
    fontWeight: '700',
    marginTop: 4,
  },
  tplBio: {
    fontSize: 12,
    lineHeight: 17,
  },
  starterStrip: {
    gap: 8,
  },
  starterChip: {
    height: 36,
    paddingHorizontal: 14,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
    overflow: 'hidden',
  },
  starterChipText: {
    fontSize: 13.5,
    fontWeight: '600',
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
