import { useLocalSearchParams, useRouter } from 'expo-router';
import { useEffect, useMemo, useState } from 'react';
import {
  ActivityIndicator,
  ScrollView,
  StyleSheet,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { BentoCard } from '@/components/glass/bento-card';
import { GlassStage } from '@/components/glass/glass-stage';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import {
  CalendarMonthPicker,
  MonthDayGridPicker,
} from '@/components/schedules/calendar-picker';
import { WheelTimePicker } from '@/components/schedules/wheel-time-picker';
import { AppIcon } from '@/components/ui/app-icon';
import { AppText as Text, AppTextInput } from '@/components/ui/app-text';
import { AvatarBadge } from '@/components/ui/avatar-badge';
import { GroupedInputRow, SegmentedPills } from '@/components/ui/glass-input';
import { ImeAwareView } from '@/components/ui/ime-provider';
import { ApiError } from '@/lib/api/client';
import { yukiApi } from '@/lib/api/yuki';
import {
  buildCronExpression,
  formatChineseDate,
  formatIntervalLabel,
  parseCronToPicker,
  parseDateKey,
  SCHEDULE_PRESETS,
  type ScheduleFrequency,
  type SchedulePreset,
} from '@/lib/formatters/chat';
import type { AssistantSchedule } from '@/lib/types/api';
import { useChat } from '@/stores/chat-store';
import { useAppTheme } from '@/theme/theme-provider';
import { concentric, Radii, Typography } from '@/theme/tokens';

const CARD_PAD = 14;
const CARD_INNER_RADIUS = concentric(Radii.card, CARD_PAD);

const FREQ_OPTIONS: readonly { value: ScheduleFrequency; label: string }[] = [
  { value: 'daily', label: '每天' },
  { value: 'weekly', label: '每周' },
  { value: 'monthly', label: '每月' },
  { value: 'interval', label: '间隔' },
  { value: 'once', label: '单次' },
];

const MIN_INTERVAL_MINUTES = 10;

const WEEKDAYS = [
  { day: 1, label: '一' },
  { day: 2, label: '二' },
  { day: 3, label: '三' },
  { day: 4, label: '四' },
  { day: 5, label: '五' },
  { day: 6, label: '六' },
  { day: 0, label: '日' },
];

function defaultFutureDate(preferred?: Date | null): Date {
  const now = new Date();
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  if (preferred && preferred.getTime() >= today.getTime()) {
    return preferred;
  }
  const tomorrow = new Date(today);
  tomorrow.setDate(today.getDate() + 1);
  return tomorrow;
}

export default function ScheduleEditorScreen() {
  const params = useLocalSearchParams<{
    scheduleId?: string;
    assistantId?: string;
    locked?: string;
    presetId?: string;
    date?: string;
  }>();

  const scheduleId = Array.isArray(params.scheduleId) ? params.scheduleId[0] : params.scheduleId;
  const paramAssistantId = Array.isArray(params.assistantId)
    ? params.assistantId[0]
    : params.assistantId;
  const locked = (Array.isArray(params.locked) ? params.locked[0] : params.locked) === '1';
  const presetId = Array.isArray(params.presetId) ? params.presetId[0] : params.presetId;
  const dateParam = Array.isArray(params.date) ? params.date[0] : params.date;

  const router = useRouter();
  const insets = useSafeAreaInsets();
  const { palette } = useAppTheme();
  const { assistants } = useChat();

  const activeAssistants = useMemo(
    () => assistants.filter((a) => !a.archived),
    [assistants],
  );

  const initialPreset = useMemo(
    () => (presetId ? (SCHEDULE_PRESETS.find((p) => p.id === presetId) ?? null) : null),
    [presetId],
  );
  const parsedDateParam = useMemo(() => parseDateKey(dateParam), [dateParam]);

  const [editing, setEditing] = useState<AssistantSchedule | null>(null);
  const [loadingExisting, setLoadingExisting] = useState(Boolean(scheduleId));

  const [selectedAssistantId, setSelectedAssistantId] = useState<string>(
    paramAssistantId || activeAssistants[0]?.id || '',
  );
  const [title, setTitle] = useState(initialPreset?.name ?? '');
  const [prompt, setPrompt] = useState(initialPreset?.prompt ?? '');
  const [frequency, setFrequency] = useState<ScheduleFrequency>(
    initialPreset ? initialPreset.frequency : parsedDateParam ? 'once' : 'daily',
  );
  const [hour, setHour] = useState(initialPreset?.hour ?? 9);
  const [minute, setMinute] = useState(initialPreset?.minute ?? 0);
  const [weekdays, setWeekdays] = useState<number[]>(
    initialPreset?.weekdays ?? [1, 2, 3, 4, 5],
  );
  const [dayOfMonth, setDayOfMonth] = useState(
    parsedDateParam ? parsedDateParam.getDate() : new Date().getDate(),
  );
  const [onceDate, setOnceDate] = useState<Date>(() => defaultFutureDate(parsedDateParam));
  const [intervalMinutes, setIntervalMinutes] = useState(30);
  const [formError, setFormError] = useState('');
  const [saving, setSaving] = useState(false);

  const minSelectableDate = useMemo(() => {
    const now = new Date();
    return new Date(now.getFullYear(), now.getMonth(), now.getDate());
  }, []);

  // 编辑模式：拉取当前定时任务并回填精确时间/日期
  useEffect(() => {
    if (!scheduleId) return;
    let active = true;
    yukiApi
      .listAllSchedules()
      .then((res) => {
        if (!active) return;
        const found = (res.items ?? []).find((s) => s.id === scheduleId);
        if (!found) {
          setFormError('未找到该定时任务');
          return;
        }
        setEditing(found);
        setSelectedAssistantId(found.assistant_id);
        setTitle(found.name);
        setPrompt(found.prompt_payload);
        if (found.schedule_type === 'once') {
          setFrequency('once');
          const d = found.run_at ? new Date(found.run_at) : null;
          if (d && !Number.isNaN(d.getTime())) {
            setOnceDate(new Date(d.getFullYear(), d.getMonth(), d.getDate()));
            setHour(d.getHours());
            setMinute(d.getMinutes());
          }
        } else if (found.schedule_type === 'interval') {
          setFrequency('interval');
          setIntervalMinutes(found.interval_minutes ?? 30);
        } else {
          const parsed = parseCronToPicker(found.cron_expr);
          setFrequency(parsed.frequency);
          setHour(parsed.hour);
          setMinute(parsed.minute);
          setWeekdays(parsed.weekdays);
          setDayOfMonth(parsed.dayOfMonth);
        }
      })
      .catch(() => {
        if (active) setFormError('加载定时任务失败');
      })
      .finally(() => {
        if (active) setLoadingExisting(false);
      });
    return () => {
      active = false;
    };
  }, [scheduleId]);

  const effectiveAssistantId =
    (locked ? paramAssistantId : '') ||
    editing?.assistant_id ||
    selectedAssistantId ||
    activeAssistants[0]?.id ||
    '';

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

  const scheduleSummary = useMemo(() => {
    const hhmm = `${String(hour).padStart(2, '0')}:${String(minute).padStart(2, '0')}`;
    if (frequency === 'once') {
      return `${formatChineseDate(onceDate)} ${hhmm}`;
    }
    if (frequency === 'interval') {
      return `每 ${formatIntervalLabel(intervalMinutes)}`;
    }
    if (frequency === 'daily') {
      return `每天 ${hhmm}`;
    }
    if (frequency === 'monthly') {
      return `每月 ${dayOfMonth} 日 ${hhmm}`;
    }
    const labels = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];
    const sorted = [...weekdays].sort((a, b) => a - b);
    if (sorted.length === 5 && !sorted.includes(0) && !sorted.includes(6)) {
      return `工作日 ${hhmm}`;
    }
    return `每${sorted.map((d) => labels[d]).join('、')} ${hhmm}`;
  }, [dayOfMonth, frequency, hour, intervalMinutes, minute, onceDate, weekdays]);

  const handleSave = async () => {
    if (saving) return;
    if (!effectiveAssistantId) {
      setFormError('请先选择执行任务的助手');
      return;
    }
    if (!title.trim() || !prompt.trim()) {
      setFormError('请填写任务名称和到点执行内容');
      return;
    }
    setFormError('');

    const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai';
    let cronExpr: string | undefined;
    let runAtIso: string | undefined;

    if (frequency === 'once') {
      const target = new Date(
        onceDate.getFullYear(),
        onceDate.getMonth(),
        onceDate.getDate(),
        hour,
        minute,
        0,
        0,
      );
      if (target.getTime() <= Date.now() + 60_000) {
        setFormError('单次提醒时间需晚于当前时间至少 1 分钟');
        return;
      }
      runAtIso = target.toISOString();
    } else if (frequency === 'interval') {
      if (!Number.isInteger(intervalMinutes) || intervalMinutes < MIN_INTERVAL_MINUTES) {
        setFormError('间隔至少 10 分钟');
        return;
      }
      if (intervalMinutes > 43200) {
        setFormError('间隔最多 30 天');
        return;
      }
    } else {
      cronExpr = buildCronExpression(frequency, hour, minute, weekdays, dayOfMonth);
    }

    setSaving(true);
    try {
      if (editing) {
        await yukiApi.updateSchedule(editing.id, {
          name: title.trim(),
          prompt_payload: prompt.trim(),
          cron_expr: editing.schedule_type === 'cron' ? cronExpr : undefined,
          interval_minutes:
            editing.schedule_type === 'interval' ? intervalMinutes : undefined,
          run_at: editing.schedule_type === 'once' ? runAtIso : undefined,
          timezone,
        });
      } else {
        await yukiApi.createSchedule(effectiveAssistantId, {
          name: title.trim(),
          schedule_type:
            frequency === 'once' ? 'once' : frequency === 'interval' ? 'interval' : 'cron',
          cron_expr: cronExpr,
          interval_minutes: frequency === 'interval' ? intervalMinutes : undefined,
          run_at: runAtIso,
          timezone,
          prompt_payload: prompt.trim(),
          enabled: true,
        });
      }
      router.back();
    } catch (err) {
      setFormError(err instanceof ApiError ? err.message : '保存失败，请稍后重试');
    } finally {
      setSaving(false);
    }
  };

  const showAssistantPicker = !editing && !locked && activeAssistants.length > 0;
  const allowFrequencySwitch = !editing;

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
        <Text style={[styles.titlePillText, { color: palette.text }]}>
          {scheduleId ? '编辑定时任务' : '新建定时任务'}
        </Text>
      </LiquidGlassSurface>

      <JellyPressable compact disabled={saving || loadingExisting} onPress={() => void handleSave()}>
        <LiquidGlassSurface
          variant="island"
          radius={Radii.pill}
          floating
          contentStyle={styles.navCircle}
        >
          {saving ? (
            <ActivityIndicator size="small" color={palette.accent} />
          ) : (
            <AppIcon name="check" size={20} color={palette.accent} />
          )}
        </LiquidGlassSurface>
      </JellyPressable>
    </View>
  );

  return (
    <GlassStage overlay={topOverlay}>
      <ImeAwareView style={styles.flex}>
        {loadingExisting ? (
          <View style={styles.loadingCenter}>
            <ActivityIndicator size="small" color={palette.accent} />
          </View>
        ) : (
          <ScrollView
            keyboardShouldPersistTaps="handled"
            contentContainerStyle={{
              paddingTop: insets.top + 68,
              paddingHorizontal: 16,
              paddingBottom: insets.bottom + 40,
              gap: 14,
            }}
          >
            {/* 快捷场景预设（新建时一键套用） */}
            {!scheduleId ? (
              <ScrollView
                horizontal
                showsHorizontalScrollIndicator={false}
                contentContainerStyle={styles.presetStrip}
              >
                {SCHEDULE_PRESETS.map((preset) => {
                  const active = title === preset.name;
                  return (
                    <JellyPressable
                      key={preset.id}
                      compact
                      onPress={() => applyPreset(preset)}
                    >
                      <View
                        key={active ? 'on' : 'off'}
                        style={[
                          styles.presetChip,
                          {
                            backgroundColor: active ? palette.accent : palette.cardSurface,
                          },
                        ]}
                      >
                        <Text
                          style={[
                            styles.presetChipText,
                            { color: active ? '#FFFFFF' : palette.text },
                          ]}
                        >
                          {preset.label}
                        </Text>
                      </View>
                    </JellyPressable>
                  );
                })}
              </ScrollView>
            ) : null}

            {/* 精确时间滚轮 + 频率 + 日历选择主卡 */}
            <BentoCard padding={CARD_PAD} contentStyle={styles.scheduleCardStack}>
              <View style={styles.summaryRow}>
                <Text style={[styles.sectionLabel, { color: palette.textSecondary }]}>
                  触发时间
                </Text>
                <Text style={[styles.summaryValue, { color: palette.accent }]}>
                  {scheduleSummary}
                </Text>
              </View>

              {frequency === 'interval' ? (
                <View style={styles.intervalRow}>
                  <Text style={[styles.sectionLabel, { color: palette.textSecondary }]}>
                    执行间隔
                  </Text>
                  <View style={styles.intervalValueRow}>
                    <AppTextInput
                      value={String(intervalMinutes)}
                      onChangeText={(text) => {
                        const digits = text.replace(/[^0-9]/g, '');
                        setIntervalMinutes(digits ? Number(digits) : 0);
                      }}
                      keyboardType="number-pad"
                      maxLength={5}
                      style={[styles.intervalInput, { color: palette.text }]}
                    />
                    <Text style={[styles.intervalUnit, { color: palette.textSecondary }]}>
                      分钟
                    </Text>
                  </View>
                </View>
              ) : (
                <WheelTimePicker
                  hour={hour}
                  minute={minute}
                  onChange={(nextH, nextM) => {
                    setHour(nextH);
                    setMinute(nextM);
                  }}
                />
              )}

              {allowFrequencySwitch ? (
                <SegmentedPills
                  options={FREQ_OPTIONS}
                  value={frequency}
                  onChange={setFrequency}
                  outerRadius={CARD_INNER_RADIUS}
                />
              ) : null}

              {frequency === 'weekly' ? (
                <View style={styles.weekRow}>
                  {WEEKDAYS.map((w) => {
                    const active = weekdays.includes(w.day);
                    return (
                      <JellyPressable key={w.day} compact onPress={() => toggleWeekday(w.day)}>
                        <View
                          key={active ? 'on' : 'off'}
                          style={[
                            styles.dayCircle,
                            { backgroundColor: active ? palette.accent : palette.fillSecondary },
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
                <MonthDayGridPicker
                  selectedDay={dayOfMonth}
                  onSelectDay={setDayOfMonth}
                />
              ) : null}

              {frequency === 'once' ? (
                <CalendarMonthPicker
                  selectedDate={onceDate}
                  minDate={minSelectableDate}
                  onSelectDate={setOnceDate}
                />
              ) : null}
            </BentoCard>

            {/* 跨助手选择执行助手 */}
            {showAssistantPicker ? (
              <View style={styles.sectionGroup}>
                <Text style={[styles.groupTitle, { color: palette.textSecondary }]}>
                  执行助手
                </Text>
                <ScrollView
                  horizontal
                  showsHorizontalScrollIndicator={false}
                  contentContainerStyle={styles.assistantStrip}
                >
                  {activeAssistants.map((a) => {
                    const active = a.id === effectiveAssistantId;
                    return (
                      <JellyPressable
                        key={a.id}
                        compact
                        onPress={() => setSelectedAssistantId(a.id)}
                      >
                        <View
                          key={active ? 'on' : 'off'}
                          style={[
                            styles.assistantPill,
                            {
                              backgroundColor: active ? palette.accent : palette.cardSurface,
                            },
                          ]}
                        >
                          <AvatarBadge name={a.name} seed={a.id} size={24} />
                          <Text
                            numberOfLines={1}
                            style={[
                              styles.assistantPillText,
                              { color: active ? '#FFFFFF' : palette.text },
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

            {/* 扁平 Inset Grouped 任务内容卡 */}
            <BentoCard padding={0} radius={Radii.card}>
              <GroupedInputRow
                label="任务名称"
                placeholder="如 每日早报、提醒喝水"
                value={title}
                onChangeText={setTitle}
              />
              <GroupedInputRow
                label="到点做什么"
                placeholder="如 总结今天值得关注的新闻发给我"
                multiline
                value={prompt}
                onChangeText={setPrompt}
                isLast
              />
            </BentoCard>

            {formError ? (
              <Text style={[styles.errorText, { color: palette.danger }]}>{formError}</Text>
            ) : null}

            <JellyPressable
              onPress={() => void handleSave()}
              disabled={saving}
              haptic="medium"
            >
              <View style={[styles.saveBtn, { backgroundColor: palette.accent }]}>
                <Text style={styles.saveBtnText}>
                  {saving ? '保存中…' : scheduleId ? '保存修改' : '保存定时任务'}
                </Text>
              </View>
            </JellyPressable>
          </ScrollView>
        )}
      </ImeAwareView>
    </GlassStage>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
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
  presetStrip: {
    gap: 8,
  },
  presetChip: {
    height: 36,
    paddingHorizontal: 14,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
    overflow: 'hidden',
  },
  presetChipText: {
    fontSize: 13,
    fontWeight: '600',
  },
  scheduleCardStack: {
    gap: 14,
  },
  summaryRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
  },
  sectionLabel: {
    fontSize: 13,
    fontWeight: '600',
  },
  summaryValue: {
    fontSize: 14,
    fontWeight: '700',
    ...Typography.tabular,
  },
  intervalRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    minHeight: 44,
  },
  intervalValueRow: {
    flexDirection: 'row',
    alignItems: 'baseline',
    gap: 6,
  },
  intervalInput: {
    minWidth: 64,
    paddingVertical: 0,
    textAlign: 'right',
    fontSize: 22,
    fontWeight: '700',
    ...Typography.tabular,
  },
  intervalUnit: {
    fontSize: 13,
    fontWeight: '600',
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
    overflow: 'hidden',
  },
  dayText: {
    fontSize: 13.5,
    fontWeight: '700',
  },
  sectionGroup: {
    gap: 8,
  },
  groupTitle: {
    fontSize: 13,
    fontWeight: '600',
    marginLeft: 12,
  },
  assistantStrip: {
    gap: 8,
  },
  assistantPill: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    paddingLeft: 6,
    paddingRight: 14,
    height: 38,
    borderRadius: Radii.pill,
    overflow: 'hidden',
  },
  assistantPillText: {
    fontSize: 13.5,
    fontWeight: '600',
    maxWidth: 120,
  },
  errorText: {
    fontSize: 13,
    textAlign: 'center',
  },
  saveBtn: {
    height: 50,
    borderRadius: Radii.control,
    alignItems: 'center',
    justifyContent: 'center',
  },
  saveBtnText: {
    color: '#FFFFFF',
    fontSize: 16,
    fontWeight: '600',
  },
});
