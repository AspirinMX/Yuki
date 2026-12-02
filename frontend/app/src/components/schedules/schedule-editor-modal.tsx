import { useState } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';
import { GlassModal, MODAL_INNER_RADIUS } from '@/components/glass/glass-modal';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { AvatarBadge } from '@/components/ui/avatar-badge';
import { GlassInput, SegmentedPills } from '@/components/ui/glass-input';
import { ApiError } from '@/lib/api/client';
import { dotApi } from '@/lib/api/dot';
import {
  buildCronExpression,
  parseCronToPicker,
  type ScheduleFrequency,
} from '@/lib/formatters/chat';
import type { Assistant, AssistantSchedule } from '@/lib/types/api';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii, Typography } from '@/theme/tokens';

export interface SchedulePreset {
  id: string;
  label: string;
  name: string;
  prompt: string;
  frequency: ScheduleFrequency;
  hour: number;
  minute: number;
  weekdays?: number[];
}

export const SCHEDULE_PRESETS: readonly SchedulePreset[] = [
  {
    id: 'morning-brief',
    label: '每日早报 08:30',
    name: '每日早报',
    prompt: '帮我整理今天值得关注的重点新闻与天气提醒，简洁发给我。',
    frequency: 'daily',
    hour: 8,
    minute: 30,
  },
  {
    id: 'noon-check',
    label: '午间提醒 12:00',
    name: '午间小休',
    prompt: '提醒我按时吃午饭、起身走动放松一下。',
    frequency: 'weekly',
    hour: 12,
    minute: 0,
    weekdays: [1, 2, 3, 4, 5],
  },
  {
    id: 'night-review',
    label: '晚间复盘 21:00',
    name: '晚间复盘',
    prompt: '问问我今天完成了哪些事，陪我花两分钟整理明天的重点待办。',
    frequency: 'daily',
    hour: 21,
    minute: 0,
  },
];

const FREQ_OPTIONS: readonly { value: ScheduleFrequency; label: string }[] = [
  { value: 'daily', label: '每天' },
  { value: 'weekly', label: '每周' },
  { value: 'monthly', label: '每月' },
  { value: 'once', label: '单次' },
];

const WEEKDAYS = [
  { day: 1, label: '一' },
  { day: 2, label: '二' },
  { day: 3, label: '三' },
  { day: 4, label: '四' },
  { day: 5, label: '五' },
  { day: 6, label: '六' },
  { day: 0, label: '日' },
];

const DAY_OFFSETS: readonly { value: string; label: string }[] = [
  { value: '0', label: '今天' },
  { value: '1', label: '明天' },
  { value: '2', label: '后天' },
];

const QUICK_HOURS = [8, 9, 12, 18, 21];

function parseOnceDate(runAt?: string | null): Date {
  if (runAt) {
    const parsed = new Date(runAt);
    if (!Number.isNaN(parsed.getTime())) return parsed;
  }
  return new Date(Date.now() + 3600_000);
}

interface ScheduleEditorModalProps {
  visible: boolean;
  editing: AssistantSchedule | null;
  assistants: Assistant[];
  /** 指定时锁定助手（如从单个助手详情页进入）；未指定时允许跨助手选择 */
  lockedAssistantId?: string;
  initialAssistantId?: string;
  initialPreset?: SchedulePreset | null;
  onClose: () => void;
  onSaved: () => void;
}

function buildInitialForm(
  editing: AssistantSchedule | null,
  assistants: Assistant[],
  lockedAssistantId?: string,
  initialAssistantId?: string,
  initialPreset?: SchedulePreset | null,
) {
  if (editing) {
    if (editing.schedule_type === 'once') {
      const d = parseOnceDate(editing.run_at);
      return {
        selectedAssistantId: editing.assistant_id,
        title: editing.name,
        prompt: editing.prompt_payload,
        frequency: 'once' as ScheduleFrequency,
        hour: d.getHours(),
        minute: d.getMinutes(),
        weekdays: [1, 2, 3, 4, 5],
        dayOfMonth: 1,
        onceDayOffset: 1,
      };
    }
    const parsed = parseCronToPicker(editing.cron_expr);
    return {
      selectedAssistantId: editing.assistant_id,
      title: editing.name,
      prompt: editing.prompt_payload,
      frequency: parsed.frequency,
      hour: parsed.hour,
      minute: parsed.minute,
      weekdays: parsed.weekdays,
      dayOfMonth: parsed.dayOfMonth,
      onceDayOffset: 1,
    };
  }

  const fallbackId = lockedAssistantId || initialAssistantId || assistants[0]?.id || '';
  if (initialPreset) {
    return {
      selectedAssistantId: fallbackId,
      title: initialPreset.name,
      prompt: initialPreset.prompt,
      frequency: initialPreset.frequency,
      hour: initialPreset.hour,
      minute: initialPreset.minute,
      weekdays: initialPreset.weekdays ?? [1, 2, 3, 4, 5],
      dayOfMonth: 1,
      onceDayOffset: 1,
    };
  }
  return {
    selectedAssistantId: fallbackId,
    title: '',
    prompt: '',
    frequency: 'daily' as ScheduleFrequency,
    hour: 9,
    minute: 0,
    weekdays: [1, 2, 3, 4, 5],
    dayOfMonth: 1,
    onceDayOffset: 1,
  };
}

export function ScheduleEditorModal(props: ScheduleEditorModalProps) {
  const { visible, onClose, editing, lockedAssistantId, initialAssistantId, initialPreset } =
    props;
  const formKey = `${editing?.id ?? 'new'}:${initialPreset?.id ?? 'blank'}:${lockedAssistantId ?? initialAssistantId ?? 'auto'}`;

  return (
    <GlassModal visible={visible} onClose={onClose} position="bottom">
      {visible ? <ScheduleEditorForm key={formKey} {...props} /> : null}
    </GlassModal>
  );
}

function ScheduleEditorForm({
  editing,
  assistants,
  lockedAssistantId,
  initialAssistantId,
  initialPreset,
  onClose,
  onSaved,
}: ScheduleEditorModalProps) {
  const { palette } = useAppTheme();
  const initial = buildInitialForm(
    editing,
    assistants,
    lockedAssistantId,
    initialAssistantId,
    initialPreset,
  );

  const [selectedAssistantId, setSelectedAssistantId] = useState<string>(
    initial.selectedAssistantId,
  );
  const [title, setTitle] = useState(initial.title);
  const [prompt, setPrompt] = useState(initial.prompt);
  const [frequency, setFrequency] = useState<ScheduleFrequency>(initial.frequency);
  const [hour, setHour] = useState(initial.hour);
  const [minute, setMinute] = useState(initial.minute);
  const [weekdays, setWeekdays] = useState<number[]>(initial.weekdays);
  const [dayOfMonth, setDayOfMonth] = useState(initial.dayOfMonth);
  const [onceDayOffset, setOnceDayOffset] = useState(initial.onceDayOffset);
  const [formError, setFormError] = useState('');
  const [saving, setSaving] = useState(false);

  const applyPreset = (preset: SchedulePreset) => {
    setTitle(preset.name);
    setPrompt(preset.prompt);
    setFrequency(preset.frequency);
    setHour(preset.hour);
    setMinute(preset.minute);
    if (preset.weekdays) {
      setWeekdays(preset.weekdays);
    }
    setFormError('');
  };

  const toggleWeekday = (day: number) => {
    setWeekdays((prev) => {
      if (prev.includes(day)) {
        return prev.length > 1 ? prev.filter((d) => d !== day) : prev;
      }
      return [...prev, day];
    });
  };

  const handleSave = async () => {
    const targetAssistantId = lockedAssistantId || editing?.assistant_id || selectedAssistantId;
    if (!targetAssistantId) {
      setFormError('请先选择执行任务的助手');
      return;
    }
    if (!title.trim() || !prompt.trim()) {
      setFormError('请填写任务名称和提醒内容');
      return;
    }
    setFormError('');

    const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai';
    let cronExpr: string | undefined;
    let runAtIso: string | undefined;

    if (frequency === 'once') {
      const target = new Date();
      target.setDate(target.getDate() + onceDayOffset);
      target.setHours(hour, minute, 0, 0);
      if (target.getTime() <= Date.now() + 60_000) {
        setFormError('单次提醒时间需晚于当前时间');
        return;
      }
      runAtIso = target.toISOString();
    } else {
      cronExpr = buildCronExpression(frequency, hour, minute, weekdays, dayOfMonth);
    }

    setSaving(true);
    try {
      if (editing) {
        await dotApi.updateSchedule(editing.id, {
          name: title.trim(),
          prompt_payload: prompt.trim(),
          cron_expr: editing.schedule_type === 'cron' ? cronExpr : undefined,
          run_at: editing.schedule_type === 'once' ? runAtIso : undefined,
          timezone,
        });
      } else {
        await dotApi.createSchedule(targetAssistantId, {
          name: title.trim(),
          schedule_type: frequency === 'once' ? 'once' : 'cron',
          cron_expr: cronExpr,
          run_at: runAtIso,
          timezone,
          prompt_payload: prompt.trim(),
          enabled: true,
        });
      }
      onClose();
      onSaved();
    } catch (err) {
      setFormError(err instanceof ApiError ? err.message : '保存失败，请稍后重试');
    } finally {
      setSaving(false);
    }
  };

  const showAssistantPicker = !editing && !lockedAssistantId && assistants.length > 0;

  return (
    <ScrollView
      style={styles.modalScroll}
      contentContainerStyle={styles.modalStack}
      showsVerticalScrollIndicator={false}
      keyboardShouldPersistTaps="handled"
    >
        <Text style={[styles.modalTitle, { color: palette.text }]}>
          {editing ? '编辑定时任务' : '新建定时任务'}
        </Text>

        {!editing ? (
          <ScrollView
            horizontal
            showsHorizontalScrollIndicator={false}
            contentContainerStyle={styles.presetStrip}
          >
            {SCHEDULE_PRESETS.map((preset) => (
              <JellyPressable key={preset.id} compact onPress={() => applyPreset(preset)}>
                <View
                  style={[
                    styles.presetTag,
                    {
                      backgroundColor:
                        title === preset.name ? palette.accentSoft : palette.fillSecondary,
                    },
                  ]}
                >
                  <Text
                    style={[
                      styles.presetTagText,
                      { color: title === preset.name ? palette.accent : palette.textSecondary },
                    ]}
                  >
                    {preset.label}
                  </Text>
                </View>
              </JellyPressable>
            ))}
          </ScrollView>
        ) : null}

        {showAssistantPicker ? (
          <View style={styles.pickerBlock}>
            <Text style={[styles.fieldLabel, { color: palette.textSecondary }]}>执行助手</Text>
            <ScrollView
              horizontal
              showsHorizontalScrollIndicator={false}
              contentContainerStyle={styles.assistantStrip}
            >
              {assistants.map((a) => {
                const active = a.id === selectedAssistantId;
                return (
                  <JellyPressable
                    key={a.id}
                    compact
                    onPress={() => setSelectedAssistantId(a.id)}
                  >
                    <View
                      style={[
                        styles.assistantChip,
                        {
                          backgroundColor: active ? palette.accentSoft : palette.fillSecondary,
                        },
                      ]}
                    >
                      <AvatarBadge name={a.name} seed={a.id} size={22} />
                      <Text
                        numberOfLines={1}
                        style={[
                          styles.assistantChipText,
                          { color: active ? palette.accent : palette.text },
                        ]}
                      >
                        {a.name}
                      </Text>
                    </View>
                  </JellyPressable>
                );
              })}
            </ScrollView>
          </View>
        ) : null}

        <GlassInput
          label="任务名称"
          placeholder="如 每日早报、提醒喝水"
          value={title}
          onChangeText={setTitle}
        />

        <GlassInput
          label="到点做什么"
          placeholder="如 总结今天的重要新闻发给我"
          multiline
          value={prompt}
          onChangeText={setPrompt}
        />

        {!editing ? (
          <SegmentedPills
            options={FREQ_OPTIONS}
            value={frequency}
            onChange={setFrequency}
            outerRadius={MODAL_INNER_RADIUS}
          />
        ) : null}

        {frequency === 'weekly' ? (
          <View style={styles.weekRow}>
            {WEEKDAYS.map((w) => {
              const active = weekdays.includes(w.day);
              return (
                <JellyPressable key={w.day} compact onPress={() => toggleWeekday(w.day)}>
                  <View
                    style={[
                      styles.dayCircle,
                      { backgroundColor: active ? palette.accent : palette.fillSubtle },
                    ]}
                  >
                    <Text
                      style={[
                        styles.dayText,
                        { color: active ? '#FFFFFF' : palette.text },
                      ]}
                    >
                      {w.label}
                    </Text>
                  </View>
                </JellyPressable>
              );
            })}
          </View>
        ) : null}

        {frequency === 'monthly' ? (
          <View style={styles.stepperRow}>
            <Text style={[styles.stepperLabel, { color: palette.textSecondary }]}>每月日期</Text>
            <View style={styles.stepperBtns}>
              <JellyPressable
                compact
                onPress={() => setDayOfMonth((d) => (d <= 1 ? 28 : d - 1))}
              >
                <View style={[styles.stepBtn, { backgroundColor: palette.fillSubtle }]}>
                  <Text style={[styles.stepBtnText, { color: palette.text }]}>−</Text>
                </View>
              </JellyPressable>
              <Text style={[styles.stepValue, { color: palette.text }]}>{dayOfMonth} 日</Text>
              <JellyPressable
                compact
                onPress={() => setDayOfMonth((d) => (d >= 28 ? 1 : d + 1))}
              >
                <View style={[styles.stepBtn, { backgroundColor: palette.fillSubtle }]}>
                  <Text style={[styles.stepBtnText, { color: palette.text }]}>+</Text>
                </View>
              </JellyPressable>
            </View>
          </View>
        ) : null}

        {frequency === 'once' ? (
          <SegmentedPills
            options={DAY_OFFSETS}
            value={String(onceDayOffset)}
            onChange={(val) => setOnceDayOffset(Number(val))}
            outerRadius={MODAL_INNER_RADIUS}
          />
        ) : null}

        <View style={[styles.clockSep, { backgroundColor: palette.divider }]} />
        <View style={styles.clockRow}>
          <View style={styles.clockCol}>
            <JellyPressable compact onPress={() => setHour((h) => (h + 1) % 24)}>
              <Text style={[styles.clockArrow, { color: palette.accent }]}>+</Text>
            </JellyPressable>
            <Text style={[styles.clockDigit, { color: palette.text }]}>
              {String(hour).padStart(2, '0')}
            </Text>
            <JellyPressable compact onPress={() => setHour((h) => (h + 23) % 24)}>
              <Text style={[styles.clockArrow, { color: palette.accent }]}>−</Text>
            </JellyPressable>
          </View>

          <Text style={[styles.clockColon, { color: palette.textTertiary }]}>:</Text>

          <View style={styles.clockCol}>
            <JellyPressable compact onPress={() => setMinute((m) => (m + 5) % 60)}>
              <Text style={[styles.clockArrow, { color: palette.accent }]}>+</Text>
            </JellyPressable>
            <Text style={[styles.clockDigit, { color: palette.text }]}>
              {String(minute).padStart(2, '0')}
            </Text>
            <JellyPressable compact onPress={() => setMinute((m) => (m + 55) % 60)}>
              <Text style={[styles.clockArrow, { color: palette.accent }]}>−</Text>
            </JellyPressable>
          </View>
        </View>
        <View style={[styles.clockSep, { backgroundColor: palette.divider }]} />

        <View style={styles.presetRow}>
          {QUICK_HOURS.map((h) => (
            <JellyPressable
              key={h}
              compact
              onPress={() => {
                setHour(h);
                setMinute(0);
              }}
            >
              <View
                style={[
                  styles.quickTimeChip,
                  {
                    backgroundColor:
                      hour === h && minute === 0 ? palette.accentSoft : palette.fillSecondary,
                  },
                ]}
              >
                <Text
                  style={[
                    styles.quickTimeText,
                    { color: hour === h && minute === 0 ? palette.accent : palette.textSecondary },
                  ]}
                >
                  {String(h).padStart(2, '0')}:00
                </Text>
              </View>
            </JellyPressable>
          ))}
        </View>

        {formError ? (
          <Text style={[styles.errorText, { color: palette.danger }]}>{formError}</Text>
        ) : null}

        <JellyPressable
          onPress={() => void handleSave()}
          disabled={saving}
          haptic="medium"
        >
          <View style={[styles.saveBtn, { backgroundColor: palette.accent }]}>
            <Text style={styles.saveBtnText}>{saving ? '保存中…' : '保存定时任务'}</Text>
          </View>
        </JellyPressable>
      </ScrollView>
  );
}

const styles = StyleSheet.create({
  modalScroll: {
    maxHeight: 590,
  },
  modalStack: {
    gap: 12,
  },
  modalTitle: {
    fontSize: 18,
    fontWeight: '700',
    textAlign: 'center',
  },
  presetStrip: {
    gap: 8,
  },
  presetTag: {
    paddingHorizontal: 12,
    paddingVertical: 7,
    borderRadius: 10,
  },
  presetTagText: {
    fontSize: 12.5,
    fontWeight: '600',
  },
  pickerBlock: {
    gap: 6,
  },
  fieldLabel: {
    fontSize: 13,
    fontWeight: '600',
    marginLeft: 2,
  },
  assistantStrip: {
    gap: 8,
  },
  assistantChip: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 7,
    paddingLeft: 5,
    paddingRight: 12,
    paddingVertical: 5,
    borderRadius: Radii.pill,
  },
  assistantChipText: {
    fontSize: 13,
    fontWeight: '600',
    maxWidth: 110,
  },
  weekRow: {
    flexDirection: 'row',
    justifyContent: 'space-between',
  },
  dayCircle: {
    width: 38,
    height: 38,
    borderRadius: 19,
    alignItems: 'center',
    justifyContent: 'center',
  },
  dayText: {
    fontSize: 13,
    fontWeight: '700',
  },
  stepperRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
  },
  stepperLabel: {
    fontSize: 14,
    fontWeight: '600',
  },
  stepperBtns: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  stepBtn: {
    width: 34,
    height: 34,
    borderRadius: 17,
    alignItems: 'center',
    justifyContent: 'center',
  },
  stepBtnText: {
    fontSize: 18,
    fontWeight: '700',
  },
  stepValue: {
    fontSize: 15,
    fontWeight: '700',
    minWidth: 44,
    textAlign: 'center',
    ...Typography.tabular,
  },
  clockSep: {
    height: StyleSheet.hairlineWidth,
  },
  clockRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 20,
    paddingVertical: 6,
  },
  clockCol: {
    alignItems: 'center',
    gap: 4,
  },
  clockArrow: {
    fontSize: 20,
    fontWeight: '700',
    paddingHorizontal: 14,
    paddingVertical: 2,
  },
  clockDigit: {
    fontSize: 32,
    fontWeight: '700',
    ...Typography.tabular,
  },
  clockColon: {
    fontSize: 28,
    fontWeight: '700',
  },
  presetRow: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    gap: 6,
  },
  quickTimeChip: {
    paddingHorizontal: 11,
    paddingVertical: 6,
    borderRadius: 10,
  },
  quickTimeText: {
    fontSize: 12,
    fontWeight: '600',
    ...Typography.tabular,
  },
  errorText: {
    fontSize: 13,
    textAlign: 'center',
  },
  saveBtn: {
    height: 48,
    borderRadius: MODAL_INNER_RADIUS,
    alignItems: 'center',
    justifyContent: 'center',
    marginTop: 4,
  },
  saveBtnText: {
    color: '#FFFFFF',
    fontSize: 15.5,
    fontWeight: '600',
  },
});
