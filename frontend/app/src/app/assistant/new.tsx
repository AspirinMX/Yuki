import { LinearGradient } from 'expo-linear-gradient';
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
import { GlassInput, SegmentedPills } from '@/components/ui/glass-input';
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
import { Radii } from '@/theme/tokens';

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
            gap: 12,
          }}
        >
          <BentoCard padding={16} contentStyle={styles.cardStack}>
            <GlassInput
              label="名字"
              placeholder="如 晨间播报员、旅行搭子"
              value={name}
              onChangeText={setName}
            />
            <GlassInput
              label="简介"
              placeholder="一句话介绍 TA 的专长"
              value={bio}
              onChangeText={setBio}
            />
            <GlassInput
              label="性格与设定"
              placeholder="描述你希望 TA 的说话风格与擅长方向"
              multiline
              value={prompt}
              onChangeText={setPrompt}
            />
          </BentoCard>

          <BentoCard padding={16} contentStyle={styles.cardStack}>
            <View style={styles.rowBetween}>
              <Text style={[styles.rowLabel, { color: palette.text }]}>联网搜索</Text>
              <Switch
                value={webSearch}
                onValueChange={setWebSearch}
                trackColor={{ false: palette.divider, true: palette.success }}
                thumbColor="#FFFFFF"
              />
            </View>

            <View style={styles.styleBlock}>
              <Text style={[styles.subLabel, { color: palette.textSecondary }]}>思考风格</Text>
              <SegmentedPills
                options={THINKING_STYLE_OPTIONS}
                value={thinking}
                onChange={setThinking}
              />
            </View>
          </BentoCard>

          {mcpServers.length > 0 ? (
            <BentoCard padding={16} contentStyle={styles.cardStack}>
              <Text style={[styles.rowLabel, { color: palette.text }]}>启用 MCP 扩展</Text>
              <View style={styles.chipWrap}>
                {mcpServers.map((srv) => {
                  const selected = selectedMcpIds.includes(srv.id);
                  return (
                    <JellyPressable key={srv.id} onPress={() => toggleMcp(srv.id)}>
                      <View
                        style={[
                          styles.mcpChip,
                          {
                            backgroundColor: selected ? palette.accentSoft : palette.divider,
                            borderColor: selected ? palette.accent : 'transparent',
                          },
                        ]}
                      >
                        <AppIcon
                          name={selected ? 'check' : 'extension'}
                          size={14}
                          color={selected ? palette.accent : palette.textSecondary}
                        />
                        <Text
                          style={[
                            styles.mcpChipText,
                            { color: selected ? palette.accent : palette.text },
                          ]}
                        >
                          {srv.name}
                        </Text>
                      </View>
                    </JellyPressable>
                  );
                })}
              </View>
            </BentoCard>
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
            <LinearGradient
              colors={[palette.accentGradient[0], palette.accentGradient[1]]}
              start={{ x: 0, y: 0 }}
              end={{ x: 1, y: 0 }}
              style={styles.submitBtn}
            >
              <Text style={styles.submitText}>{saving ? '创建中…' : '创建并开始聊天'}</Text>
            </LinearGradient>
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
    gap: 14,
  },
  rowBetween: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
  },
  rowLabel: {
    fontSize: 15,
    fontWeight: '600',
  },
  subLabel: {
    fontSize: 13,
    fontWeight: '600',
    marginBottom: 8,
  },
  styleBlock: {
    marginTop: 2,
  },
  chipWrap: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    gap: 8,
  },
  mcpChip: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    paddingHorizontal: 12,
    paddingVertical: 8,
    borderRadius: Radii.pill,
    borderWidth: 1,
  },
  mcpChipText: {
    fontSize: 13,
    fontWeight: '600',
  },
  errorText: {
    fontSize: 13,
    textAlign: 'center',
  },
  submitWrap: {
    marginTop: 6,
  },
  submitBtn: {
    height: 50,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  submitText: {
    color: '#FFFFFF',
    fontSize: 16,
    fontWeight: '700',
  },
});
