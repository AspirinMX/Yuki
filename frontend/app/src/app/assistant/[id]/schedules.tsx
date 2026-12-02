import { LinearGradient } from 'expo-linear-gradient';
import { useLocalSearchParams, useRouter } from 'expo-router';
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
import { GlassInput, SegmentedPills } from '@/components/ui/glass-input';
import { ApiError } from '@/lib/api/client';
import { dotApi } from '@/lib/api/dot';
import {
  buildCronExpression,
  formatScheduleHuman,
  parseCronToPicker,
  type ScheduleFrequency,
} from '@/lib/formatters/chat';
import type { AssistantSchedule } from '@/lib/types/api';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii, Typography } from '@/theme/tokens';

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

const DAY_OFFSETS = [
  { offset: 0, label: '今天' },
  { offset: 1, label: '明天' },
  { offset: 2, label: '后天' },
];

const QUICK_HOURS = [8, 9, 12, 18, 21];

function parseOnceDate(runAt?: string | null): Date {
  if (runAt) {
    const parsed = new Date(runAt);
    if (!Number.isNaN(parsed.getTime())) return parsed;
  }
  return new Date(Date.now() + 3600_000);
}

export default function SchedulesScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const assistantId = Array.isArray(id) ? id[0] : id;
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const { palette } = useAppTheme();

  const [items, setItems] = useState<AssistantSchedule[]>([]);
  const [loading, setLoading] = useState(true);

  const [editorOpen, setEditorOpen] = useState(false);
  const [editing, setEditing] = useState<AssistantSchedule | null>(null);
  const [title, setTitle] = useState('');
  const [prompt, setPrompt] = useState('');
  const [frequency, setFrequency] = useState<ScheduleFrequency>('daily');
  const [hour, setHour] = useState(9);
  const [minute, setMinute] = useState(0);
  const [weekdays, setWeekdays] = useState<number[]>([1, 2, 3, 4, 5]);
  const [dayOfMonth, setDayOfMonth] = useState(1);
  const [onceDayOffset, setOnceDayOffset] = useState(1);
  const [formError, setFormError] = useState('');
  const [saving, setSaving] = useState(false);

  const [deleteTarget, setDeleteTarget] = useState<AssistantSchedule | null>(null);
  const [deleting, setDeleting] = useState(false);

  const loadList = useCallback(async () => {
    if (!assistantId) return;
    try {
      const res = await dotApi.listSchedules(assistantId);
      setItems(res.items ?? []);
    } finally {
      setLoading(false);
    }
  }, [assistantId]);

  useEffect(() => {
    void loadList();
  }, [loadList]);

  const openCreate = () => {
    setEditing(null);
    setTitle('');
    setPrompt('');
    setFrequency('daily');
    setHour(9);
    setMinute(0);
    setWeekdays([1, 2, 3, 4, 5]);
    setDayOfMonth(1);
    setOnceDayOffset(1);
    setFormError('');
    setEditorOpen(true);
  };

  const openEdit = (sched: AssistantSchedule) => {
    setEditing(sched);
    setTitle(sched.name);
    setPrompt(sched.prompt_payload);
    setFormError('');
    if (sched.schedule_type === 'once') {
      setFrequency('once');
      const d = parseOnceDate(sched.run_at);
      setHour(d.getHours());
      setMinute(d.getMinutes());
      setOnceDayOffset(1);
    } else {
      const parsed = parseCronToPicker(sched.cron_expr);
      setFrequency(parsed.frequency);
      setHour(parsed.hour);
      setMinute(parsed.minute);
      setWeekdays(parsed.weekdays);
      setDayOfMonth(parsed.dayOfMonth);
    }
    setEditorOpen(true);
  };

  const handleToggleEnabled = async (sched: AssistantSchedule, next: boolean) => {
    setItems((prev) => prev.map((s) => (s.id === sched.id ? { ...s, enabled: next } : s)));
    try {
      await dotApi.updateSchedule(sched.id, { enabled: next });
    } catch {
      setItems((prev) => prev.map((s) => (s.id === sched.id ? { ...s, enabled: !next } : s)));
    }
  };

  const handleSave = async () => {
    if (!assistantId) return;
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
        await dotApi.createSchedule(assistantId, {
          name: title.trim(),
          schedule_type: frequency === 'once' ? 'once' : 'cron',
          cron_expr: cronExpr,
          run_at: runAtIso,
          timezone,
          prompt_payload: prompt.trim(),
          enabled: true,
        });
      }
      setEditorOpen(false);
      await loadList();
    } catch (err) {
      setFormError(err instanceof ApiError ? err.message : '保存失败，请稍后重试');
    } finally {
      setSaving(false);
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

  const toggleWeekday = (day: number) => {
    setWeekdays((prev) => {
      if (prev.includes(day)) {
        return prev.length > 1 ? prev.filter((d) => d !== day) : prev;
      }
      return [...prev, day];
    });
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
        <Text style={[styles.titlePillText, { color: palette.text }]}>定时任务</Text>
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
        ) : items.length === 0 ? (
          <BentoCard padding={28}>
            <View style={styles.emptyBox}>
              <View style={[styles.emptyIcon, { backgroundColor: palette.warningSoft }]}>
                <AppIcon name="clock" size={26} color={palette.warning} />
              </View>
              <Text style={[styles.emptyTitle, { color: palette.text }]}>还没有定时任务</Text>
              <JellyPressable onPress={openCreate}>
                <View style={[styles.emptyBtn, { backgroundColor: palette.accent }]}>
                  <Text style={styles.emptyBtnText}>添加定时任务</Text>
                </View>
              </JellyPressable>
            </View>
          </BentoCard>
        ) : (
          items.map((sched) => (
            <BentoCard key={sched.id} padding={16} onPress={() => openEdit(sched)}>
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
                  <Text style={[styles.schedName, { color: palette.text }]}>{sched.name}</Text>
                </View>

                <Switch
                  value={sched.enabled}
                  onValueChange={(val) => void handleToggleEnabled(sched, val)}
                  trackColor={{ false: palette.divider, true: palette.success }}
                  thumbColor="#FFFFFF"
                />
              </View>

              <View style={styles.schedBottom}>
                <Text
                  numberOfLines={2}
                  style={[styles.schedPayload, { color: palette.textSecondary }]}
                >
                  {sched.prompt_payload}
                </Text>
                <JellyPressable
                  compact
                  onPress={() => setDeleteTarget(sched)}
                  hitSlop={8}
                >
                  <AppIcon name="trash" size={17} color={palette.textTertiary} />
                </JellyPressable>
              </View>
            </BentoCard>
          ))
        )}
      </ScrollView>

      <GlassModal
        visible={editorOpen}
        onClose={() => setEditorOpen(false)}
        position="bottom"
      >
        <ScrollView style={styles.modalScroll} contentContainerStyle={styles.modalStack}>
          <Text style={[styles.modalTitle, { color: palette.text }]}>
            {editing ? '编辑定时任务' : '新建定时任务'}
          </Text>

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
                        { backgroundColor: active ? palette.accent : palette.divider },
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
                  <View style={[styles.stepBtn, { backgroundColor: palette.divider }]}>
                    <Text style={[styles.stepBtnText, { color: palette.text }]}>−</Text>
                  </View>
                </JellyPressable>
                <Text style={[styles.stepValue, { color: palette.text }]}>{dayOfMonth} 日</Text>
                <JellyPressable
                  compact
                  onPress={() => setDayOfMonth((d) => (d >= 28 ? 1 : d + 1))}
                >
                  <View style={[styles.stepBtn, { backgroundColor: palette.divider }]}>
                    <Text style={[styles.stepBtnText, { color: palette.text }]}>+</Text>
                  </View>
                </JellyPressable>
              </View>
            </View>
          ) : null}

          {frequency === 'once' ? (
            <View style={styles.presetRow}>
              {DAY_OFFSETS.map((item) => {
                const active = onceDayOffset === item.offset;
                return (
                  <JellyPressable
                    key={item.offset}
                    onPress={() => setOnceDayOffset(item.offset)}
                    style={styles.flexOne}
                  >
                    <View
                      style={[
                        styles.presetChip,
                        { backgroundColor: active ? palette.accentSoft : palette.divider },
                      ]}
                    >
                      <Text
                        style={[
                          styles.presetText,
                          { color: active ? palette.accent : palette.text },
                        ]}
                      >
                        {item.label}
                      </Text>
                    </View>
                  </JellyPressable>
                );
              })}
            </View>
          ) : null}

          {/* 可视化大号时间步进器 */}
          <View style={[styles.clockBox, { backgroundColor: palette.divider }]}>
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
                        hour === h && minute === 0 ? palette.accentSoft : palette.divider,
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
            <LinearGradient
              colors={[palette.accentGradient[0], palette.accentGradient[1]]}
              start={{ x: 0, y: 0 }}
              end={{ x: 1, y: 0 }}
              style={styles.saveBtn}
            >
              <Text style={styles.saveBtnText}>{saving ? '保存中…' : '保存定时任务'}</Text>
            </LinearGradient>
          </JellyPressable>
        </ScrollView>
      </GlassModal>

      <GlassConfirmModal
        visible={deleteTarget !== null}
        title={deleteTarget ? `删除「${deleteTarget.name}」` : '删除定时任务'}
        message="删除后助手将不再按此计划主动提醒你。"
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
    fontSize: 20,
    fontWeight: '700',
    ...Typography.tabular,
  },
  schedName: {
    fontSize: 15,
    fontWeight: '600',
  },
  schedBottom: {
    flexDirection: 'row',
    alignItems: 'flex-end',
    justifyContent: 'space-between',
    gap: 12,
    marginTop: 10,
  },
  schedPayload: {
    flex: 1,
    fontSize: 13.5,
    lineHeight: 19,
  },
  modalScroll: {
    maxHeight: 560,
  },
  modalStack: {
    gap: 12,
  },
  modalTitle: {
    fontSize: 18,
    fontWeight: '700',
    textAlign: 'center',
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
  clockBox: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 18,
    paddingVertical: 10,
    borderRadius: 20,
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
  flexOne: { flex: 1 },
  presetChip: {
    height: 36,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  presetText: {
    fontSize: 13,
    fontWeight: '600',
  },
  quickTimeChip: {
    paddingHorizontal: 11,
    paddingVertical: 6,
    borderRadius: Radii.pill,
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
