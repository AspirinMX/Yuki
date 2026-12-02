import * as Haptics from 'expo-haptics';
import type { ReactNode } from 'react';
import {
  Platform,
  Pressable,
  type GestureResponderEvent,
  type StyleProp,
  type ViewStyle,
} from 'react-native';
import Animated, {
  useAnimatedStyle,
  useReducedMotion,
  useSharedValue,
  withSpring,
  withTiming,
} from 'react-native-reanimated';
import { SPRING_JELLY_PRESS, SPRING_JELLY_SQUISH } from '@/theme/motion';

const AnimatedPressable = Animated.createAnimatedComponent(Pressable);

interface JellyPressableProps {
  children: ReactNode;
  onPress?: (event: GestureResponderEvent) => void;
  onLongPress?: (event: GestureResponderEvent) => void;
  disabled?: boolean;
  /** 紧凑圆按钮使用等比微压，卡片/胶囊使用非等比果冻微扁 */
  compact?: boolean;
  haptic?: 'light' | 'medium' | 'none';
  style?: StyleProp<ViewStyle>;
  hitSlop?: number;
}

export function JellyPressable({
  children,
  onPress,
  onLongPress,
  disabled = false,
  compact = false,
  haptic = 'light',
  style,
  hitSlop,
}: JellyPressableProps) {
  const reducedMotion = useReducedMotion();
  const scaleX = useSharedValue(1);
  const scaleY = useSharedValue(1);
  const opacity = useSharedValue(1);

  const animatedStyle = useAnimatedStyle(() => ({
    transform: [{ scaleX: scaleX.value }, { scaleY: scaleY.value }],
    opacity: opacity.value,
  }));

  const triggerHaptic = () => {
    if (haptic === 'none' || Platform.OS === 'web') return;
    const styleEnum =
      haptic === 'medium'
        ? Haptics.ImpactFeedbackStyle.Medium
        : Haptics.ImpactFeedbackStyle.Light;
    Haptics.impactAsync(styleEnum).catch(() => undefined);
  };

  const handlePressIn = () => {
    if (disabled) return;
    if (reducedMotion) {
      opacity.set(withTiming(0.75, { duration: 90 }));
      return;
    }
    if (compact) {
      scaleX.set(withSpring(0.91, SPRING_JELLY_SQUISH));
      scaleY.set(withSpring(0.91, SPRING_JELLY_SQUISH));
    } else {
      scaleX.set(withSpring(1.022, SPRING_JELLY_SQUISH));
      scaleY.set(withSpring(0.955, SPRING_JELLY_SQUISH));
    }
  };

  const handlePressOut = () => {
    if (reducedMotion) {
      opacity.set(withTiming(1, { duration: 120 }));
      return;
    }
    scaleX.set(withSpring(1, SPRING_JELLY_PRESS));
    scaleY.set(withSpring(1, SPRING_JELLY_PRESS));
  };

  const handlePress = (event: GestureResponderEvent) => {
    if (disabled) return;
    triggerHaptic();
    onPress?.(event);
  };

  const handleLongPress = (event: GestureResponderEvent) => {
    if (disabled || !onLongPress) return;
    if (Platform.OS !== 'web') {
      Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Medium).catch(() => undefined);
    }
    onLongPress(event);
  };

  return (
    <AnimatedPressable
      disabled={disabled}
      hitSlop={hitSlop}
      onPressIn={handlePressIn}
      onPressOut={handlePressOut}
      onPress={handlePress}
      onLongPress={onLongPress ? handleLongPress : undefined}
      style={[animatedStyle, disabled ? { opacity: 0.48 } : null, style]}
    >
      {children}
    </AnimatedPressable>
  );
}
