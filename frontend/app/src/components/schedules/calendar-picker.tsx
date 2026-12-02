import * as Haptics from 'expo-haptics';
import { useMemo, useState } from 'react';
import { Platform, Pressable, StyleSheet, Text, View } from 'react-native';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { AppIcon } from '@/components/ui/app-icon';
import { toDateKey } from '@/lib/formatters/chat';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii, Typography } from '@/theme/tokens';

const WEEKDAY_HEADERS = ['一', '二', '三', '四', '五', '六', '日'] as const;
const MONTH_DAYS = Array.from({ length: 31 }, (_, i) => i + 1);

function startOfDay(date: Date): Date {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate());
}

interface CalendarMonthPickerProps {
  selectedDate: Date;
  onSelectDate: (date: Date) => void;
  /** 设定最小可选日期（如单次定时任务禁止选过去日期） */
  minDate?: Date;
  /** 存在定时任务的日期键（YYYY-MM-DD），会在对应日期下方绘制圆点标记 */
  markedDateKeys?: ReadonlySet<string>;
  /** 切换浏览月份时回调，便于外部按月计算事件标记点 */
  onMonthChange?: (year: number, monthIndex: number) => void;
}

export function CalendarMonthPicker({
  selectedDate,
  onSelectDate,
  minDate,
  markedDateKeys,
  onMonthChange,
}: CalendarMonthPickerProps) {
  const { palette } = useAppTheme();
  const [viewYear, setViewYear] = useState(selectedDate.getFullYear());
  const [viewMonth, setViewMonth] = useState(selectedDate.getMonth());

  const today = useMemo(() => startOfDay(new Date()), []);
  const todayKey = useMemo(() => toDateKey(today), [today]);
  const selectedKey = toDateKey(selectedDate);
  const minDayMs = minDate ? startOfDay(minDate).getTime() : null;

  const cells = useMemo(() => {
    const firstDay = new Date(viewYear, viewMonth, 1);
    // 周一作为每周首列（0=周一 ... 6=周日）
    const leadingBlanks = (firstDay.getDay() + 6) % 7;
    const daysInMonth = new Date(viewYear, viewMonth + 1, 0).getDate();

    const list: (Date | null)[] = [];
    for (let i = 0; i < leadingBlanks; i += 1) {
      list.push(null);
    }
    for (let d = 1; d <= daysInMonth; d += 1) {
      list.push(new Date(viewYear, viewMonth, d));
    }
    while (list.length % 7 !== 0) {
      list.push(null);
    }
    return list;
  }, [viewYear, viewMonth]);

  const goPrevMonth = () => {
    const nextYear = viewMonth === 0 ? viewYear - 1 : viewYear;
    const nextMonth = viewMonth === 0 ? 11 : viewMonth - 1;
    setViewYear(nextYear);
    setViewMonth(nextMonth);
    onMonthChange?.(nextYear, nextMonth);
  };

  const goNextMonth = () => {
    const nextYear = viewMonth === 11 ? viewYear + 1 : viewYear;
    const nextMonth = viewMonth === 11 ? 0 : viewMonth + 1;
    setViewYear(nextYear);
    setViewMonth(nextMonth);
    onMonthChange?.(nextYear, nextMonth);
  };

  const goToday = () => {
    setViewYear(today.getFullYear());
    setViewMonth(today.getMonth());
    onMonthChange?.(today.getFullYear(), today.getMonth());
    if (Platform.OS !== 'web') {
      Haptics.selectionAsync().catch(() => undefined);
    }
    onSelectDate(today);
  };

  const isViewingCurrentMonth =
    viewYear === today.getFullYear() && viewMonth === today.getMonth();

  return (
    <View style={styles.calendarWrap}>
      {/* 月份切换头 */}
      <View style={styles.monthHeader}>
        <Text style={[styles.monthTitle, { color: palette.text }]}>
          {viewYear} 年 {viewMonth + 1} 月
        </Text>

        <View style={styles.monthControls}>
          {!isViewingCurrentMonth || selectedKey !== todayKey ? (
            <JellyPressable compact onPress={goToday}>
              <View style={[styles.todayPill, { backgroundColor: palette.accentSoft }]}>
                <Text style={[styles.todayPillText, { color: palette.accent }]}>今天</Text>
              </View>
            </JellyPressable>
          ) : null}

          <JellyPressable compact onPress={goPrevMonth}>
            <View style={[styles.navArrow, { backgroundColor: palette.fillSecondary }]}>
              <AppIcon name="back" size={16} color={palette.text} />
            </View>
          </JellyPressable>

          <JellyPressable compact onPress={goNextMonth}>
            <View style={[styles.navArrow, { backgroundColor: palette.fillSecondary }]}>
              <AppIcon name="chevron-right" size={16} color={palette.text} />
            </View>
          </JellyPressable>
        </View>
      </View>

      {/* 周历表头 */}
      <View style={styles.weekHeaderRow}>
        {WEEKDAY_HEADERS.map((w) => (
          <View key={w} style={styles.dayCell}>
            <Text style={[styles.weekHeaderText, { color: palette.textTertiary }]}>{w}</Text>
          </View>
        ))}
      </View>

      {/* 日期网格 */}
      <View style={styles.gridWrap}>
        {cells.map((cellDate, idx) => {
          if (!cellDate) {
            return <View key={`blank-${idx}`} style={styles.dayCell} />;
          }
          const key = toDateKey(cellDate);
          const isSelected = key === selectedKey;
          const isToday = key === todayKey;
          const isDisabled = minDayMs !== null && cellDate.getTime() < minDayMs;
          const hasMark = markedDateKeys?.has(key) ?? false;

          return (
            <Pressable
              key={key}
              disabled={isDisabled}
              onPress={() => {
                if (Platform.OS !== 'web') {
                  Haptics.selectionAsync().catch(() => undefined);
                }
                onSelectDate(cellDate);
              }}
              style={styles.dayCell}
            >
              <View style={styles.dayCircle}>
                {isSelected || isToday ? (
                  <View
                    key={isSelected ? 'selected' : 'today'}
                    pointerEvents="none"
                    style={[
                      styles.dayCircleFill,
                      {
                        backgroundColor: isSelected ? palette.accent : palette.accentSoft,
                      },
                    ]}
                  />
                ) : null}
                <Text
                  style={[
                    styles.dayNumber,
                    {
                      color: isSelected
                        ? '#FFFFFF'
                        : isToday
                          ? palette.accent
                          : palette.text,
                      fontWeight: isSelected || isToday ? '700' : '500',
                      opacity: isDisabled ? 0.25 : 1,
                    },
                  ]}
                >
                  {cellDate.getDate()}
                </Text>
                {hasMark ? (
                  <View
                    key={isSelected ? 'dot-sel' : 'dot-def'}
                    style={[
                      styles.markDot,
                      {
                        backgroundColor: isSelected ? '#FFFFFF' : palette.accent,
                        opacity: isDisabled ? 0.3 : 1,
                      },
                    ]}
                  />
                ) : null}
              </View>
            </Pressable>
          );
        })}
      </View>
    </View>
  );
}

interface MonthDayGridPickerProps {
  selectedDay: number;
  onSelectDay: (day: number) => void;
}

/**
 * 每月 1–31 日点选网格（替代低效的加减步进器）。
 */
export function MonthDayGridPicker({ selectedDay, onSelectDay }: MonthDayGridPickerProps) {
  const { palette } = useAppTheme();

  return (
    <View style={styles.domWrap}>
      <Text style={[styles.domHeader, { color: palette.textSecondary }]}>
        每月第 {selectedDay} 日触发
      </Text>
      <View style={styles.gridWrap}>
        {MONTH_DAYS.map((day) => {
          const active = day === selectedDay;
          return (
            <Pressable
              key={day}
              onPress={() => {
                if (Platform.OS !== 'web') {
                  Haptics.selectionAsync().catch(() => undefined);
                }
                onSelectDay(day);
              }}
              style={styles.domCell}
            >
              <View style={styles.domCircle}>
                <View
                  key={active ? 'on' : 'off'}
                  pointerEvents="none"
                  style={[
                    styles.domCircleFill,
                    {
                      backgroundColor: active ? palette.accent : palette.fillSecondary,
                    },
                  ]}
                />
                <Text
                  style={[
                    styles.domNum,
                    {
                      color: active ? '#FFFFFF' : palette.text,
                      fontWeight: active ? '700' : '500',
                    },
                  ]}
                >
                  {day}
                </Text>
              </View>
            </Pressable>
          );
        })}
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  calendarWrap: {
    gap: 8,
  },
  monthHeader: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    marginBottom: 2,
  },
  monthTitle: {
    fontSize: 16,
    fontWeight: '700',
    ...Typography.tabular,
  },
  monthControls: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
  },
  todayPill: {
    height: 28,
    paddingHorizontal: 10,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  todayPillText: {
    fontSize: 12,
    fontWeight: '600',
  },
  navArrow: {
    width: 30,
    height: 30,
    borderRadius: 15,
    alignItems: 'center',
    justifyContent: 'center',
  },
  weekHeaderRow: {
    flexDirection: 'row',
  },
  weekHeaderText: {
    fontSize: 12,
    fontWeight: '600',
  },
  gridWrap: {
    flexDirection: 'row',
    flexWrap: 'wrap',
  },
  dayCell: {
    width: '14.2857%',
    alignItems: 'center',
    justifyContent: 'center',
    paddingVertical: 3,
  },
  dayCircle: {
    width: 38,
    height: 38,
    borderRadius: 19,
    alignItems: 'center',
    justifyContent: 'center',
    position: 'relative',
  },
  dayCircleFill: {
    position: 'absolute',
    top: 0,
    left: 0,
    width: 38,
    height: 38,
    borderRadius: 19,
    overflow: 'hidden',
  },
  dayNumber: {
    fontSize: 14.5,
    ...Typography.tabular,
  },
  markDot: {
    position: 'absolute',
    bottom: 4,
    width: 4,
    height: 4,
    borderRadius: 2,
    overflow: 'hidden',
  },
  domWrap: {
    gap: 8,
  },
  domHeader: {
    fontSize: 13,
    fontWeight: '600',
  },
  domCell: {
    width: '14.2857%',
    alignItems: 'center',
    justifyContent: 'center',
    paddingVertical: 3,
  },
  domCircle: {
    width: 34,
    height: 34,
    borderRadius: 17,
    alignItems: 'center',
    justifyContent: 'center',
    position: 'relative',
  },
  domCircleFill: {
    position: 'absolute',
    top: 0,
    left: 0,
    width: 34,
    height: 34,
    borderRadius: 17,
    overflow: 'hidden',
  },
  domNum: {
    fontSize: 13.5,
    ...Typography.tabular,
  },
});
