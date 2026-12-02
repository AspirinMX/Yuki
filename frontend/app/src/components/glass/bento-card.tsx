import type { ReactNode } from 'react';
import { StyleSheet, type StyleProp, type ViewStyle } from 'react-native';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { Radii } from '@/theme/tokens';

interface BentoCardProps {
  children: ReactNode;
  onPress?: () => void;
  onLongPress?: () => void;
  style?: StyleProp<ViewStyle>;
  contentStyle?: StyleProp<ViewStyle>;
  padding?: number;
}

export function BentoCard({
  children,
  onPress,
  onLongPress,
  style,
  contentStyle,
  padding = 14,
}: BentoCardProps) {
  const card = (
    <LiquidGlassSurface
      variant="bento"
      radius={Radii.bento}
      interactive={Boolean(onPress)}
      contentStyle={[{ padding }, contentStyle]}
      style={!onPress ? style : undefined}
    >
      {children}
    </LiquidGlassSurface>
  );

  if (onPress || onLongPress) {
    return (
      <JellyPressable onPress={onPress} onLongPress={onLongPress} style={[styles.pressWrap, style]}>
        {card}
      </JellyPressable>
    );
  }

  return card;
}

const styles = StyleSheet.create({
  pressWrap: {
    flexShrink: 1,
  },
});
