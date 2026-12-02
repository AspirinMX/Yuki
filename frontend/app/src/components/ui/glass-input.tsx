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
import { Radii } from '@/theme/tokens';

interface GlassInputProps extends TextInputProps {
  label?: string;
  icon?: AppIconName;
}

export function GlassInput({ label, icon, style, multiline, ...rest }: GlassInputProps) {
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
            backgroundColor: palette.inputBg,
            borderColor: palette.inputBorder,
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
}

export function SegmentedPills<T extends string>({
  options,
  value,
  onChange,
}: SegmentedPillsProps<T>) {
  const { palette } = useAppTheme();

  return (
    <View style={[styles.segmentWrap, { backgroundColor: palette.divider }]}>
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
                active ? { backgroundColor: palette.glassSheetTint } : null,
              ]}
            >
              <Text
                style={[
                  styles.segmentText,
                  {
                    color: active ? palette.accent : palette.textSecondary,
                    fontWeight: active ? '700' : '500',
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
  fieldWrap: {
    gap: 6,
  },
  label: {
    fontSize: 13,
    fontWeight: '600',
    marginLeft: 4,
  },
  inputBox: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 48,
    paddingHorizontal: 14,
    borderRadius: 16,
    borderWidth: 1,
  },
  inputBoxMultiline: {
    alignItems: 'flex-start',
    paddingVertical: 12,
  },
  input: {
    flex: 1,
    fontSize: 15,
    paddingVertical: 0,
  },
  inputMultiline: {
    minHeight: 84,
    lineHeight: 22,
  },
  segmentWrap: {
    flexDirection: 'row',
    padding: 4,
    borderRadius: Radii.pill,
    gap: 4,
  },
  segmentFlex: {
    flex: 1,
  },
  segmentItem: {
    height: 36,
    borderRadius: Radii.pill,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: 10,
  },
  segmentText: {
    fontSize: 13,
  },
});
