import {
  StyleSheet,
  Text,
  TextInput,
  View,
  type TextInputProps,
} from 'react-native';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { AppIcon, type AppIconName } from '@/components/ui/app-icon';
import { useAppTheme } from '@/theme/theme-provider';
import { concentric, Radii } from '@/theme/tokens';

const DEFAULT_MODAL_FIELD_RADIUS = concentric(Radii.modal, 16);
const DEFAULT_SEGMENT_OUTER_RADIUS = concentric(Radii.card, 14);
const SEGMENT_PAD = 3;

interface GroupedInputRowProps extends TextInputProps {
  label?: string;
  icon?: AppIconName;
  isLast?: boolean;
}

/**
 * 苹果 iOS Inset Grouped 扁平表单行：
 * 放置在单层 BentoCard(padding={0}) 内，无额外边框盒与嵌套背景，仅以发丝线分隔。
 */
export function GroupedInputRow({
  label,
  icon,
  isLast = false,
  style,
  multiline,
  ...rest
}: GroupedInputRowProps) {
  const { palette } = useAppTheme();

  return (
    <View style={styles.groupedWrap}>
      <View style={[styles.groupedRow, multiline ? styles.groupedRowMultiline : null]}>
        {label ? (
          <Text style={[styles.groupedLabel, { color: palette.textSecondary }]}>{label}</Text>
        ) : null}
        <View style={[styles.groupedFieldLine, multiline ? styles.groupedFieldTop : null]}>
          {icon ? (
            <View style={multiline ? styles.iconTop : undefined}>
              <AppIcon name={icon} size={18} color={palette.textTertiary} />
            </View>
          ) : null}
          <TextInput
            placeholderTextColor={palette.textTertiary}
            multiline={multiline}
            textAlignVertical={multiline ? 'top' : 'center'}
            style={[
              styles.input,
              multiline ? styles.inputMultiline : null,
              { color: palette.text },
              style,
            ]}
            {...rest}
          />
        </View>
      </View>
      {!isLast ? (
        <View style={[styles.groupedDivider, { backgroundColor: palette.divider }]} />
      ) : null}
    </View>
  );
}

interface GlassInputProps extends TextInputProps {
  label?: string;
  icon?: AppIconName;
  /** 同心圆角：位于 GlassModal(R=28, pad=16) 中时默认为 12 */
  radius?: number;
}

/**
 * 弹窗/独立场景使用的无描边轻量输入框（杜绝“框中套框”）。
 */
export function GlassInput({
  label,
  icon,
  radius = DEFAULT_MODAL_FIELD_RADIUS,
  style,
  multiline,
  ...rest
}: GlassInputProps) {
  const { palette } = useAppTheme();

  return (
    <View style={styles.fieldWrap}>
      {label ? (
        <Text style={[styles.label, { color: palette.textSecondary }]}>{label}</Text>
      ) : null}
      <View
        style={[
          styles.inputBox,
          multiline ? styles.inputBoxMultiline : null,
          {
            backgroundColor: palette.fillSecondary,
            borderRadius: radius,
          },
        ]}
      >
        {icon ? <AppIcon name={icon} size={18} color={palette.textTertiary} /> : null}
        <TextInput
          placeholderTextColor={palette.textTertiary}
          multiline={multiline}
          textAlignVertical={multiline ? 'top' : 'center'}
          style={[
            styles.input,
            multiline ? styles.inputMultiline : null,
            { color: palette.text },
            style,
          ]}
          {...rest}
        />
      </View>
    </View>
  );
}

interface SegmentedOption<T extends string> {
  value: T;
  label: string;
}

interface SegmentedPillsProps<T extends string> {
  options: readonly SegmentedOption<T>[];
  value: T;
  onChange: (next: T) => void;
  /** 外槽圆角，应严格由外层容器 concentric(R_outer, pad) 传入，默认 10 */
  outerRadius?: number;
}

export function SegmentedPills<T extends string>({
  options,
  value,
  onChange,
  outerRadius = DEFAULT_SEGMENT_OUTER_RADIUS,
}: SegmentedPillsProps<T>) {
  const { palette } = useAppTheme();
  const innerRadius = concentric(outerRadius, SEGMENT_PAD);

  return (
    <View
      style={[
        styles.segmentWrap,
        {
          backgroundColor: palette.fillSubtle,
          borderRadius: outerRadius,
        },
      ]}
    >
      {options.map((opt) => {
        const active = opt.value === value;
        return (
          <JellyPressable
            key={opt.value}
            onPress={() => onChange(opt.value)}
            style={styles.segmentFlex}
          >
            <View
              style={[
                styles.segmentItem,
                { borderRadius: innerRadius },
                active ? { backgroundColor: palette.cardSurface } : null,
              ]}
            >
              <Text
                style={[
                  styles.segmentText,
                  {
                    color: active ? palette.text : palette.textSecondary,
                    fontWeight: active ? '600' : '500',
                  },
                ]}
              >
                {opt.label}
              </Text>
            </View>
          </JellyPressable>
        );
      })}
    </View>
  );
}

const styles = StyleSheet.create({
  groupedWrap: {
    width: '100%',
  },
  groupedRow: {
    paddingHorizontal: 16,
    paddingVertical: 12,
    gap: 5,
  },
  groupedRowMultiline: {
    paddingVertical: 14,
  },
  groupedLabel: {
    fontSize: 12,
    fontWeight: '600',
  },
  groupedFieldLine: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 28,
  },
  groupedFieldTop: {
    alignItems: 'flex-start',
  },
  iconTop: {
    marginTop: 2,
  },
  groupedDivider: {
    height: StyleSheet.hairlineWidth,
    marginLeft: 16,
  },
  fieldWrap: {
    gap: 6,
  },
  label: {
    fontSize: 13,
    fontWeight: '600',
    marginLeft: 2,
  },
  inputBox: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 46,
    paddingHorizontal: 14,
  },
  inputBoxMultiline: {
    alignItems: 'flex-start',
    paddingVertical: 12,
  },
  input: {
    flex: 1,
    fontSize: 15.5,
    paddingVertical: 0,
  },
  inputMultiline: {
    minHeight: 84,
    lineHeight: 22,
  },
  segmentWrap: {
    flexDirection: 'row',
    padding: SEGMENT_PAD,
    gap: 3,
  },
  segmentFlex: {
    flex: 1,
  },
  segmentItem: {
    height: 34,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: 10,
  },
  segmentText: {
    fontSize: 13.5,
  },
});
