import { LinearGradient } from 'expo-linear-gradient';
import { useLocalSearchParams, useRouter } from 'expo-router';
import { useEffect, useState } from 'react';
import {
  KeyboardAvoidingView,
  Platform,
  ScrollView,
  StyleSheet,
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
  effortToThinkingStyle,
  THINKING_STYLE_OPTIONS,
  thinkingStyleToEffort,
  type ThinkingStyle,
} from '@/lib/formatters/chat';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii } from '@/theme/tokens';

export default function EditAssistantScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const assistantId = Array.isArray(id) ? id[0] : id;
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const { palette } = useAppTheme();
  const { assistants, upsertAssistantLocal } = useChat();

  const existing = assistants.find((a) => a.id === assistantId);

  const [name, setName] = useState(existing?.name ?? '');
  const [bio, setBio] = useState(existing?.bio ?? '');
  const [prompt, setPrompt] = useState(existing?.system_prompt ?? '');
  const [thinking, setThinking] = useState<ThinkingStyle>(
    effortToThinkingStyle(existing?.model_config?.reasoning_effort),
  );
  const [errorMsg, setErrorMsg] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (existing || !assistantId) return;
    dotApi
      .getAssistant(assistantId)
      .then((a) => {
        setName(a.name);
        setBio(a.bio);
        setPrompt(a.system_prompt);
        setThinking(effortToThinkingStyle(a.model_config?.reasoning_effort));
      })
      .catch(() => undefined);
  }, [assistantId, existing]);

  const handleSave = async () => {
    if (!assistantId) return;
    if (!name.trim()) {
      setErrorMsg('名字不能为空');
      return;
    }
    setErrorMsg('');
    setSaving(true);
    try {
      const updated = await dotApi.updateAssistant(assistantId, {
        name: name.trim(),
        bio: bio.trim(),
        system_prompt: prompt.trim(),
        model_config: {
          ...(existing?.model_config ?? {}),
          reasoning_effort: thinkingStyleToEffort(thinking),
        },
      });
      upsertAssistantLocal(updated);
      router.back();
    } catch (err) {
      setErrorMsg(err instanceof ApiError ? err.message : '保存失败，请稍后重试');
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
        <Text style={[styles.titlePillText, { color: palette.text }]}>编辑设定</Text>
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
          <BentoCard padding={16} contentStyle={styles.stack}>
            <GlassInput label="名字" value={name} onChangeText={setName} />
            <GlassInput label="简介" value={bio} onChangeText={setBio} />
            <GlassInput
              label="性格与设定"
              multiline
              value={prompt}
              onChangeText={setPrompt}
            />
          </BentoCard>

          <BentoCard padding={16} contentStyle={styles.stack}>
            <Text style={[styles.subLabel, { color: palette.textSecondary }]}>思考风格</Text>
            <SegmentedPills
              options={THINKING_STYLE_OPTIONS}
              value={thinking}
              onChange={setThinking}
            />
          </BentoCard>

          {errorMsg ? (
            <Text style={[styles.errorText, { color: palette.danger }]}>{errorMsg}</Text>
          ) : null}

          <JellyPressable
            onPress={() => void handleSave()}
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
              <Text style={styles.submitText}>{saving ? '保存中…' : '保存'}</Text>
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
  stack: {
    gap: 14,
  },
  subLabel: {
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
