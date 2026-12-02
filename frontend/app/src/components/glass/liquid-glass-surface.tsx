import { BlurView } from 'expo-blur';
import { GlassView, isLiquidGlassAvailable } from 'expo-glass-effect';
import { LinearGradient } from 'expo-linear-gradient';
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
  /** 仅悬浮于 BlurTargetView 之上（即 overlay 层）时开启实时背景采集；在 BlurTargetView 内部的卡片走轻透玻璃层避免自采循环 */
  floating?: boolean;
  style?: StyleProp<ViewStyle>;
  contentStyle?: StyleProp<ViewStyle>;
  children: ReactNode;
}

const VARIANT_DEFAULTS: Record<GlassVariant, { radius: number; intensity: number; elevation: number }> = {
  island: { radius: Radii.island, intensity: 44, elevation: 10 },
  bento: { radius: Radii.bento, intensity: 30, elevation: 3 },
  chip: { radius: Radii.pill, intensity: 28, elevation: 2 },
  sheet: { radius: 30, intensity: 52, elevation: 14 },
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

  const tintColor =
    variant === 'island'
      ? palette.glassIslandTint
      : variant === 'sheet'
        ? palette.glassSheetTint
        : variant === 'chip'
          ? palette.glassChipTint
          : palette.glassBentoTint;

  // iOS 26+ 自动无缝升级为原生 Liquid Glass
  if (Platform.OS === 'ios' && isLiquidGlassAvailable()) {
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

  const canAndroidBlur = Platform.OS === 'android' && floating && blurTarget != null;

  return (
    <View
      style={[
        styles.shadowBase,
        {
          borderRadius,
          shadowColor: palette.glassShadow,
          elevation: Platform.OS === 'android' ? preset.elevation : 0,
        },
        style,
      ]}
    >
      {/* 外层 1px 镜面高光折射边框 */}
      <LinearGradient
        colors={[palette.glassBorderTop, palette.glassBorderMid, palette.glassBorderBottom]}
        start={{ x: 0.08, y: 0 }}
        end={{ x: 0.92, y: 1 }}
        style={[styles.rimGradient, { borderRadius }]}
      >
        <View style={[styles.clipInner, { borderRadius: Math.max(borderRadius - 1, 0) }]}>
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

          {/* 液态通透染色层 */}
          <View
            pointerEvents="none"
            style={[StyleSheet.absoluteFill, { backgroundColor: tintColor }]}
          />

          {/* 顶部柔和镜面内高光带 */}
          <LinearGradient
            pointerEvents="none"
            colors={[palette.glassInnerHighlight, 'transparent']}
            start={{ x: 0.5, y: 0 }}
            end={{ x: 0.5, y: 0.42 }}
            style={styles.topSpecular}
          />

          <View style={[styles.contentLayer, contentStyle]}>{children}</View>
        </View>
      </LinearGradient>
    </View>
  );
}

const styles = StyleSheet.create({
  shadowBase: {
    shadowOffset: { width: 0, height: 8 },
    shadowOpacity: 1,
    shadowRadius: 18,
  },
  rimGradient: {
    padding: 1,
  },
  clipInner: {
    overflow: 'hidden',
    position: 'relative',
  },
  topSpecular: {
    position: 'absolute',
    top: 0,
    left: 0,
    right: 0,
    height: 28,
  },
  contentLayer: {
    position: 'relative',
  },
  iosContent: {
    overflow: 'hidden',
  },
});
