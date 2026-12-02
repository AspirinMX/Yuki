import { BlurView } from 'expo-blur';
import { GlassView, isLiquidGlassAvailable } from 'expo-glass-effect';
import type { ReactNode } from 'react';
import { Platform, StyleSheet, View, type StyleProp, type ViewStyle } from 'react-native';
import { useGlassTarget } from '@/components/glass/glass-stage';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii } from '@/theme/tokens';

export type GlassVariant = 'island' | 'bento' | 'chip' | 'sheet';

interface LiquidGlassSurfaceProps {
  variant?: GlassVariant;
  radius?: number;
  interactive?: boolean;
  /** 仅悬浮于 BlurTargetView 之上（即 overlay 层）时开启实时背景模糊；普通内容卡走纯净苹果实体卡层 */
  floating?: boolean;
  style?: StyleProp<ViewStyle>;
  contentStyle?: StyleProp<ViewStyle>;
  children: ReactNode;
}

const VARIANT_DEFAULTS: Record<GlassVariant, { radius: number; intensity: number; elevation: number }> = {
  island: { radius: Radii.island, intensity: 46, elevation: 8 },
  bento: { radius: Radii.card, intensity: 0, elevation: 0 },
  chip: { radius: Radii.pill, intensity: 36, elevation: 3 },
  sheet: { radius: Radii.modal, intensity: 52, elevation: 12 },
};

export function LiquidGlassSurface({
  variant = 'bento',
  radius,
  interactive = false,
  floating = false,
  style,
  contentStyle,
  children,
}: LiquidGlassSurfaceProps) {
  const { palette, mode } = useAppTheme();
  const blurTarget = useGlassTarget();
  const preset = VARIANT_DEFAULTS[variant];
  const borderRadius = radius ?? preset.radius;

  // 非悬浮的普通 Bento 卡片：纯净苹果实体卡片层（无背景图依赖、无多余嵌套描边层）
  if (!floating && variant === 'bento') {
    return (
      <View
        style={[
          styles.solidCard,
          {
            borderRadius,
            backgroundColor: palette.cardSurface,
            borderColor: palette.cardBorder,
          },
          style,
          contentStyle,
        ]}
      >
        {children}
      </View>
    );
  }

  // iOS 26+ 悬浮岛屿自动升级为原生 Liquid Glass
  if (Platform.OS === 'ios' && floating && isLiquidGlassAvailable()) {
    return (
      <GlassView
        glassEffectStyle="regular"
        isInteractive={interactive}
        style={[
          styles.shadowBase,
          {
            borderRadius,
            shadowColor: palette.glassShadow,
          },
          style,
        ]}
      >
        <View style={[styles.iosContent, { borderRadius }, contentStyle]}>{children}</View>
      </GlassView>
    );
  }

  const tintColor =
    variant === 'sheet' ? palette.glassSheetTint : palette.glassIslandTint;

  const canAndroidBlur = Platform.OS === 'android' && floating && blurTarget != null;

  return (
    <View
      style={[
        styles.shadowBase,
        {
          borderRadius,
          shadowColor: palette.glassShadow,
          elevation: Platform.OS === 'android' ? preset.elevation : 0,
          borderWidth: 1,
          borderColor: palette.glassBorder,
          overflow: 'hidden',
        },
        style,
      ]}
    >
      {canAndroidBlur ? (
        <BlurView
          blurTarget={blurTarget}
          blurMethod="dimezisBlurViewSdk31Plus"
          intensity={preset.intensity}
          blurReductionFactor={4}
          tint={mode === 'dark' ? 'dark' : 'light'}
          style={StyleSheet.absoluteFill}
        />
      ) : Platform.OS === 'ios' && floating ? (
        <BlurView
          intensity={preset.intensity}
          tint={mode === 'dark' ? 'systemChromeMaterialDark' : 'systemChromeMaterialLight'}
          style={StyleSheet.absoluteFill}
        />
      ) : null}

      <View
        pointerEvents="none"
        style={[StyleSheet.absoluteFill, { backgroundColor: tintColor }]}
      />

      <View style={[styles.contentLayer, contentStyle]}>{children}</View>
    </View>
  );
}

const styles = StyleSheet.create({
  solidCard: {
    borderWidth: StyleSheet.hairlineWidth,
    overflow: 'hidden',
  },
  shadowBase: {
    shadowOffset: { width: 0, height: 6 },
    shadowOpacity: 1,
    shadowRadius: 16,
  },
  contentLayer: {
    position: 'relative',
  },
  iosContent: {
    overflow: 'hidden',
  },
});
