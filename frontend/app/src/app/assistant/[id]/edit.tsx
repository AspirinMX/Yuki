import { useLocalSearchParams, useRouter } from 'expo-router';
import { useEffect, useState } from 'react';
import { ScrollView, StyleSheet, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { BentoCard } from '@/components/glass/bento-card';
import { GlassStage } from '@/components/glass/glass-stage';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { AppIcon } from '@/components/ui/app-icon';
import { AppText as Text } from '@/components/ui/app-text';
import { GroupedInputRow, SegmentedPills } from '@/components/ui/glass-input';
import { ImeAwareView } from '@/components/ui/ime-provider';
import { ApiError } from '@/lib/api/client';
import { yukiApi } from '@/lib/api/yuki';
import {
  effortToThinkingStyle,
  getThinkingStyleOptions,
  thinkingStyleToEffort,
  type ThinkingStyle,
} from '@/lib/formatters/chat';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { concentric, Radii } from '@/theme/tokens';
import { useAppTranslation } from '@/lib/i18n/provider';

const CARD_PAD = 14;
const CARD_INNER_RADIUS = concentric(Radii.card, CARD_PAD);

export default function EditAssistantScreen() {
  const { t } = useAppTranslation();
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
    yukiApi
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
      setErrorMsg(t('assistant.nameRequired'));
      return;
    }
    setErrorMsg('');
    setSaving(true);
    try {
      const updated = await yukiApi.updateAssistant(assistantId, {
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
      setErrorMsg(err instanceof ApiError ? err.message : t('common.saveFailed'));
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
        <Text style={[styles.titlePillText, { color: palette.text }]}>{t('assistant.edit')}</Text>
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
          <BentoCard padding={0} radius={Radii.card}>
            <GroupedInputRow label={t('assistant.name')} value={name} onChangeText={setName} />
            <GroupedInputRow label={t('assistant.description')} value={bio} onChangeText={setBio} />
            <GroupedInputRow
              label={t('assistant.personality')}
              multiline
              value={prompt}
              onChangeText={setPrompt}
              isLast
            />
          </BentoCard>

          <BentoCard padding={CARD_PAD} contentStyle={styles.stack}>
            <Text style={[styles.subLabel, { color: palette.textSecondary }]}>{t('assistant.thinking')}</Text>
            <SegmentedPills
              options={getThinkingStyleOptions(t)}
              value={thinking}
              onChange={setThinking}
              outerRadius={CARD_INNER_RADIUS}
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
            <View style={[styles.submitBtn, { backgroundColor: palette.accent }]}>
              <Text style={styles.submitText}>{saving ? t('common.saving') : t('common.save')}</Text>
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
  stack: {
    gap: 10,
  },
  subLabel: {
    fontSize: 12.5,
    fontWeight: '600',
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
