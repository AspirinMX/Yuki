import { useMemo } from 'react';
import { StyleSheet, View } from 'react-native';
import Svg, { G, Polygon, Text as SvgText } from 'react-native-svg';
import { AppText as Text } from '@/components/ui/app-text';
import { hapticTap } from '@/lib/haptics';
import type { CreditDailyBucket } from '@/lib/types/api';
import { useAppTheme } from '@/theme/theme-provider';
import { Typography } from '@/theme/tokens';

export type HeatmapMetric = 'spend' | 'tokens' | 'sandbox';

interface PrismShade {
  top: string;
  left: string;
  right: string;
}

const EMPTY_SHADE: Record<'light' | 'dark', PrismShade> = {
  light: { top: '#EFEFF4', left: '#DFDFE6', right: '#CECED6' },
  dark: { top: '#2C2C2E', left: '#222224', right: '#18181A' },
};

const METRIC_SHADES: Record<HeatmapMetric, readonly [PrismShade, PrismShade, PrismShade, PrismShade]> = {
  // Warm gold -> amber -> vivid orange (echoing classic 3D isometric contribution bars)
  spend: [
    { top: '#FCE588', left: '#EDCE5A', right: '#D9B436' },
    { top: '#FBBF24', left: '#E5A10C', right: '#C68404' },
    { top: '#F97316', left: '#DC5B0A', right: '#B84505' },
    { top: '#EA580C', left: '#C84205', right: '#9A3104' },
  ],
  // Apple blue spectrum
  tokens: [
    { top: '#93C5FD', left: '#6DAEF8', right: '#4D92E6' },
    { top: '#60A5FA', left: '#3B82F6', right: '#2563EB' },
    { top: '#2F88FF', left: '#0A6EE8', right: '#0055C4' },
    { top: '#007AFF', left: '#005EC4', right: '#004699' },
  ],
  // Emerald / green spectrum
  sandbox: [
    { top: '#86EFAC', left: '#5CDE8C', right: '#3EC471' },
    { top: '#34D399', left: '#1EB981', right: '#129A69' },
    { top: '#10B981', left: '#059669', right: '#047857' },
    { top: '#059669', left: '#047857', right: '#065F46' },
  ],
};

export const METRIC_ACCENT: Record<HeatmapMetric, { light: string; dark: string }> = {
  spend: { light: '#EA580C', dark: '#FF9F0A' },
  tokens: { light: '#007AFF', dark: '#0A84FF' },
  sandbox: { light: '#10B981', dark: '#30D158' },
};

export function getDailyMetricValue(day: CreditDailyBucket, metric: HeatmapMetric): number {
  switch (metric) {
    case 'spend':
      return day.spend_usd_micros;
    case 'tokens':
      return day.total_tokens;
    case 'sandbox':
      return day.sandbox_seconds;
  }
}

interface IsometricHeatmap3DProps {
  month: string; // YYYY-MM
  days: CreditDailyBucket[];
  metric: HeatmapMetric;
  selectedDate: string | null;
  onSelectDate: (day: CreditDailyBucket | null) => void;
  legendLowLabel: string;
  legendHighLabel: string;
  weekdayLabels: readonly string[]; // 7 compact labels starting Monday
}

interface GridCell {
  row: number;
  col: number;
  dayNum: number;
  date: string;
  bucket: CreditDailyBucket;
  value: number;
  level: 0 | 1 | 2 | 3 | 4;
  height: number;
}

const STEP_X = 24;
const STEP_Y = 13.5;
const TILE_GAP = 0.86;
const MIN_H = 4.5;
const MAX_H = 46;

function parseYearMonth(month: string): { year: number; monthIndex: number } {
  const parts = month.split('-');
  const y = Number(parts[0]);
  const m = Number(parts[1]);
  if (!Number.isFinite(y) || !Number.isFinite(m) || m < 1 || m > 12) {
    const now = new Date();
    return { year: now.getFullYear(), monthIndex: now.getMonth() };
  }
  return { year: y, monthIndex: m - 1 };
}

function fmtPt(x: number, y: number): string {
  return `${x.toFixed(1)},${y.toFixed(1)}`;
}

export function IsometricHeatmap3D({
  month,
  days,
  metric,
  selectedDate,
  onSelectDate,
  legendLowLabel,
  legendHighLabel,
  weekdayLabels,
}: IsometricHeatmap3DProps) {
  const { palette } = useAppTheme();
  const mode = palette.mode;
  const isDark = mode === 'dark';
  const shades = METRIC_SHADES[metric];
  const emptyShade = EMPTY_SHADE[mode];

  const { cells, viewBox, colHeaders } = useMemo(() => {
    const { year, monthIndex } = parseYearMonth(month);
    const daysInMonth = new Date(year, monthIndex + 1, 0).getDate();
    // Monday = 0 .. Sunday = 6
    const firstWeekdayMon = (new Date(year, monthIndex, 1).getDay() + 6) % 7;

    const byDate = new Map<string, CreditDailyBucket>();
    for (const d of days) {
      byDate.set(d.date, d);
    }

    let maxVal = 0;
    const rawCells: {
      row: number;
      col: number;
      dayNum: number;
      date: string;
      bucket: CreditDailyBucket;
      value: number;
    }[] = [];

    for (let dayNum = 1; dayNum <= daysInMonth; dayNum += 1) {
      const dateStr = `${year}-${String(monthIndex + 1).padStart(2, '0')}-${String(dayNum).padStart(2, '0')}`;
      const bucket: CreditDailyBucket = byDate.get(dateStr) ?? {
        date: dateStr,
        spend_usd_micros: 0,
        total_tokens: 0,
        input_tokens: 0,
        cached_input_tokens: 0,
        output_tokens: 0,
        sandbox_seconds: 0,
        search_calls: 0,
      };
      const value = Math.max(0, getDailyMetricValue(bucket, metric));
      if (value > maxVal) maxVal = value;
      const offset = firstWeekdayMon + (dayNum - 1);
      rawCells.push({
        row: Math.floor(offset / 7),
        col: offset % 7,
        dayNum,
        date: dateStr,
        bucket,
        value,
      });
    }

    const built: GridCell[] = rawCells.map((c) => {
      if (c.value <= 0 || maxVal <= 0) {
        return { ...c, level: 0, height: MIN_H };
      }
      const ratio = c.value / maxVal;
      const eased = Math.pow(ratio, 0.72);
      const height = MIN_H + 4 + eased * (MAX_H - MIN_H - 4);
      let level: 1 | 2 | 3 | 4 = 1;
      if (ratio >= 0.72) level = 4;
      else if (ratio >= 0.42) level = 3;
      else if (ratio >= 0.16) level = 2;
      return { ...c, level, height };
    });

    // Painter's algorithm: draw back-to-front by (row + col), then col
    built.sort((a, b) => a.row + a.col - (b.row + b.col) || a.col - b.col);

    const numRows = Math.ceil((firstWeekdayMon + daysInMonth) / 7);
    const hw = STEP_X * TILE_GAP;
    const hh = STEP_Y * TILE_GAP;

    let minX = Infinity;
    let maxX = -Infinity;
    let minY = Infinity;
    let maxY = -Infinity;

    for (let r = 0; r < numRows; r += 1) {
      for (let c = 0; c < 7; c += 1) {
        const cx = (c - r) * STEP_X;
        const cy = (c + r) * STEP_Y;
        minX = Math.min(minX, cx - hw);
        maxX = Math.max(maxX, cx + hw);
        minY = Math.min(minY, cy - hh - MAX_H);
        maxY = Math.max(maxY, cy + hh);
      }
    }

    // Weekday headers along the top-right edge (row = -0.82, col = 0..6)
    const headers: { col: number; x: number; y: number }[] = [];
    for (let col = 0; col < 7; col += 1) {
      const cx = (col - -0.82) * STEP_X;
      const cy = (col + -0.82) * STEP_Y;
      minX = Math.min(minX, cx - 10);
      maxX = Math.max(maxX, cx + 12);
      minY = Math.min(minY, cy - 12);
      headers.push({ col, x: cx, y: cy });
    }

    const padX = 10;
    const padTop = 8;
    const padBottom = 8;
    const vbX = minX - padX;
    const vbY = minY - padTop;
    const vbW = maxX - minX + padX * 2;
    const vbH = maxY - minY + padTop + padBottom;

    return {
      cells: built,
      viewBox: `${vbX.toFixed(1)} ${vbY.toFixed(1)} ${vbW.toFixed(1)} ${vbH.toFixed(1)}`,
      colHeaders: headers,
    };
  }, [days, metric, month]);

  const hw = STEP_X * TILE_GAP;
  const hh = STEP_Y * TILE_GAP;
  const selectedStroke = isDark ? '#FFFFFF' : '#111827';

  return (
    <View style={styles.container}>
      <View style={styles.svgFrame}>
        <Svg width="100%" height={176} viewBox={viewBox} preserveAspectRatio="xMidYMid meet">
          {colHeaders.map((hdr) => (
            <SvgText
              key={`wd-${hdr.col}`}
              x={hdr.x}
              y={hdr.y}
              fontSize={9}
              fontWeight="600"
              fill={palette.textTertiary}
              textAnchor="middle"
            >
              {weekdayLabels[hdr.col] ?? ''}
            </SvgText>
          ))}

          {cells.map((cell) => {
            const cx = (cell.col - cell.row) * STEP_X;
            const cy = (cell.col + cell.row) * STEP_Y;
            const h = cell.height;
            const shade = cell.level === 0 ? emptyShade : shades[cell.level - 1];
            const isSelected = selectedDate === cell.date;

            // Base diamond corners
            const rx = cx + hw;
            const ry = cy;
            const bx = cx;
            const by = cy + hh;
            const lx = cx - hw;
            const ly = cy;

            // Top diamond corners (lifted by -h)
            const ttx = cx;
            const tty = cy - hh - h;
            const trx = cx + hw;
            const tryY = cy - h;
            const tbx = cx;
            const tby = cy + hh - h;
            const tlx = cx - hw;
            const tly = cy - h;

            const leftFace = `${fmtPt(tlx, tly)} ${fmtPt(tbx, tby)} ${fmtPt(bx, by)} ${fmtPt(lx, ly)}`;
            const rightFace = `${fmtPt(tbx, tby)} ${fmtPt(trx, tryY)} ${fmtPt(rx, ry)} ${fmtPt(bx, by)}`;
            const topFace = `${fmtPt(ttx, tty)} ${fmtPt(trx, tryY)} ${fmtPt(tbx, tby)} ${fmtPt(tlx, tly)}`;

            return (
              <G
                key={cell.date}
                onPress={() => {
                  hapticTap();
                  onSelectDate(isSelected ? null : cell.bucket);
                }}
              >
                <Polygon points={leftFace} fill={shade.left} />
                <Polygon points={rightFace} fill={shade.right} />
                <Polygon
                  points={topFace}
                  fill={shade.top}
                  stroke={isSelected ? selectedStroke : undefined}
                  strokeWidth={isSelected ? 1.8 : 0}
                  strokeLinejoin="round"
                />
              </G>
            );
          })}
        </Svg>
      </View>

      <View style={styles.legendRow}>
        <Text style={[styles.legendHint, Typography.tabular, { color: palette.textTertiary }]}>
          {month}
        </Text>
        <View style={styles.legendScale}>
          <Text style={[styles.legendText, { color: palette.textTertiary }]}>{legendLowLabel}</Text>
          <View style={[styles.legendSwatch, { backgroundColor: emptyShade.top }]} />
          {shades.map((s, idx) => (
            <View key={idx} style={[styles.legendSwatch, { backgroundColor: s.top }]} />
          ))}
          <Text style={[styles.legendText, { color: palette.textTertiary }]}>{legendHighLabel}</Text>
        </View>
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    width: '100%',
  },
  svgFrame: {
    width: '100%',
    height: 176,
    alignItems: 'center',
    justifyContent: 'center',
  },
  legendRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    marginTop: 2,
    paddingHorizontal: 2,
  },
  legendHint: {
    fontSize: 11,
    fontWeight: '600',
  },
  legendScale: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 4,
  },
  legendText: {
    fontSize: 11,
    fontWeight: '500',
  },
  legendSwatch: {
    width: 10,
    height: 10,
    borderRadius: 3,
  },
});
