import { useEffect, useState } from 'react';
import { StyleSheet, View } from 'react-native';
import Animated, {
  FadeIn,
  FadeInUp,
  FadeOut,
  FadeOutUp,
  LinearTransition,
  useAnimatedStyle,
  useReducedMotion,
  useSharedValue,
  withRepeat,
  withSequence,
  withTiming,
} from 'react-native-reanimated';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { AppIcon } from '@/components/ui/app-icon';
import { AppText as Text } from '@/components/ui/app-text';
import { useAppTheme } from '@/theme/theme-provider';
import { concentric, Radii } from '@/theme/tokens';
import { useAppTranslation } from '@/lib/i18n/provider';

const EXPANDED_RADIUS = 24;
const EXPANDED_PAD = 10;
const STOP_BTN_RADIUS = concentric(EXPANDED_RADIUS, EXPANDED_PAD);

interface LiveIslandProps {
  visible: boolean;
  label: string;
  tone?: 'accent' | 'warning';
  canStop?: boolean;
  stopping?: boolean;
  onStop?: () => void;
}

export function LiveIsland({
  visible,
  label,
  tone = 'accent',
  canStop = false,
  stopping = false,
  onStop,
}: LiveIslandProps) {
  const { t } = useAppTranslation();
  const { palette } = useAppTheme();
  const reducedMotion = useReducedMotion();
  const [expanded, setExpanded] = useState(false);
  const [prevVisible, setPrevVisible] = useState(visible);
  if (prevVisible !== visible) {
    setPrevVisible(visible);
    if (!visible && expanded) {
      setExpanded(false);
    }
  }
  const pulse = useSharedValue(1);

  useEffect(() => {
    if (!visible) {
      pulse.set(1);
      return;
    }
    if (reducedMotion) {
      pulse.set(1);
      return;
    }
    pulse.set(
      withRepeat(
        withSequence(
          withTiming(0.42, { duration: 750 }),
          withTiming(1, { duration: 750 }),
        ),
        -1,
        false,
      ),
    );
  }, [visible, reducedMotion, pulse]);

  const isExpanded = visible && expanded;

  const dotStyle = useAnimatedStyle(() => ({
    opacity: pulse.value,
    transform: [{ scale: 0.85 + pulse.value * 0.2 }],
  }));

  if (!visible) {
    return null;
  }

  const dotColor = tone === 'warning' ? palette.warning : palette.accent;

  return (
    <Animated.View
      entering={reducedMotion ? FadeIn.duration(150) : FadeInUp.springify().damping(16).stiffness(280)}
      exiting={reducedMotion ? FadeOut.duration(120) : FadeOutUp.duration(180)}
      layout={reducedMotion ? undefined : LinearTransition.springify().damping(16).stiffness(260)}
      style={styles.centerWrap}
    >
      <JellyPressable
        onPress={canStop ? () => setExpanded((prev) => !prev) : undefined}
        haptic="light"
      >
        <LiquidGlassSurface
          variant="island"
          radius={isExpanded ? EXPANDED_RADIUS : Radii.pill}
          floating
          interactive={canStop}
          contentStyle={[styles.islandBody, isExpanded ? styles.islandExpanded : null]}
        >
          <View style={styles.row}>
            <Animated.View style={[styles.pulseDot, { backgroundColor: dotColor }, dotStyle]} />
            <Text numberOfLines={1} style={[styles.label, { color: palette.text }]}>
              {label}
            </Text>
            {canStop ? (
              <AppIcon
                name={isExpanded ? 'close' : 'more'}
                size={14}
                color={palette.textSecondary}
              />
            ) : null}
          </View>

          {isExpanded && canStop && onStop ? (
            <View style={styles.stopRow}>
              <JellyPressable
                onPress={() => {
                  setExpanded(false);
                  onStop();
                }}
                disabled={stopping}
                haptic="medium"
              >
                <View style={[styles.stopBtn, { backgroundColor: palette.dangerSoft }]}>
                  <AppIcon name="stop" size={15} color={palette.danger} />
                  <Text style={[styles.stopText, { color: palette.danger }]}>
                    {stopping ? t('chat.stopping') : t('chat.stop')}
                  </Text>
                </View>
              </JellyPressable>
            </View>
          ) : null}
        </LiquidGlassSurface>
      </JellyPressable>
    </Animated.View>
  );
}

const styles = StyleSheet.create({
  centerWrap: {
    alignItems: 'center',
    marginTop: 6,
  },
  islandBody: {
    paddingHorizontal: 14,
    paddingVertical: 8,
  },
  islandExpanded: {
    padding: EXPANDED_PAD,
    minWidth: 210,
  },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 8,
  },
  pulseDot: {
    width: 8,
    height: 8,
    borderRadius: 4,
  },
  label: {
    fontSize: 13,
    fontWeight: '600',
    maxWidth: 210,
  },
  stopRow: {
    marginTop: 10,
    width: '100%',
  },
  stopBtn: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 6,
    paddingHorizontal: 14,
    paddingVertical: 8,
    borderRadius: STOP_BTN_RADIUS,
  },
  stopText: {
    fontSize: 13,
    fontWeight: '600',
  },
});
