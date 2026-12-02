import * as Haptics from 'expo-haptics';
import { useEffect } from 'react';
import { Platform, Pressable, StyleSheet, Text, View } from 'react-native';
import Animated, {
  useAnimatedStyle,
  useSharedValue,
  withSequence,
  withSpring,
} from 'react-native-reanimated';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { AppIcon, type AppIconName } from '@/components/ui/app-icon';
import { SPRING_JELLY_PRESS } from '@/theme/motion';
import { useAppTheme } from '@/theme/theme-provider';
import { Radii, Typography } from '@/theme/tokens';

export type MainTabKey = 'index' | 'explore' | 'profile';

interface TabItemDef {
  key: MainTabKey;
  label: string;
  icon: AppIconName;
  activeIcon: AppIconName;
}

const TAB_ITEMS: readonly TabItemDef[] = [
  { key: 'index', label: '消息', icon: 'chat', activeIcon: 'chat-filled' },
  { key: 'explore', label: '发现', icon: 'compass', activeIcon: 'compass-filled' },
  { key: 'profile', label: '我的', icon: 'person', activeIcon: 'person-filled' },
];

const ITEM_WIDTH = 94;

interface FloatingIslandDockProps {
  activeTab: MainTabKey;
  totalUnread?: number;
  onSelect: (tab: MainTabKey) => void;
}

export function FloatingIslandDock({
  activeTab,
  totalUnread = 0,
  onSelect,
}: FloatingIslandDockProps) {
  const insets = useSafeAreaInsets();
  const { palette } = useAppTheme();

  const activeIndex = Math.max(
    0,
    TAB_ITEMS.findIndex((item) => item.key === activeTab),
  );

  const translateX = useSharedValue(activeIndex * ITEM_WIDTH);
  const pillStretch = useSharedValue(1);

  useEffect(() => {
    translateX.set(withSpring(activeIndex * ITEM_WIDTH, SPRING_JELLY_PRESS));
    pillStretch.set(
      withSequence(
        withSpring(1.13, { damping: 14, stiffness: 460, mass: 0.5 }),
        withSpring(1, SPRING_JELLY_PRESS),
      ),
    );
  }, [activeIndex, translateX, pillStretch]);

  const indicatorStyle = useAnimatedStyle(() => ({
    transform: [{ translateX: translateX.value }, { scaleX: pillStretch.value }],
  }));

  const bottomOffset = Math.max(insets.bottom, 10) + 10;

  return (
    <View
      pointerEvents="box-none"
      style={[styles.dockWrapper, { bottom: bottomOffset }]}
    >
      <LiquidGlassSurface
        variant="island"
        radius={Radii.pill}
        floating
        interactive
        contentStyle={styles.dockInner}
      >
        <Animated.View
          pointerEvents="none"
          style={[
            styles.activePill,
            { backgroundColor: palette.accentSoft },
            indicatorStyle,
          ]}
        />

        {TAB_ITEMS.map((item) => {
          const isFocused = item.key === activeTab;
          const tint = isFocused ? palette.accent : palette.textSecondary;

          return (
            <Pressable
              key={item.key}
              accessibilityRole="button"
              accessibilityState={isFocused ? { selected: true } : {}}
              onPress={() => {
                if (Platform.OS !== 'web') {
                  Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Light).catch(() => undefined);
                }
                if (!isFocused) {
                  onSelect(item.key);
                }
              }}
              style={styles.tabItem}
            >
              <View style={styles.iconBox}>
                <AppIcon
                  name={isFocused ? item.activeIcon : item.icon}
                  size={21}
                  color={tint}
                />
                {item.key === 'index' && totalUnread > 0 ? (
                  <View style={[styles.badge, { backgroundColor: palette.danger }]}>
                    <Text style={styles.badgeText}>
                      {totalUnread > 99 ? '99+' : totalUnread}
                    </Text>
                  </View>
                ) : null}
              </View>
              <Text
                style={[
                  styles.label,
                  {
                    color: tint,
                    fontWeight: isFocused ? '600' : '500',
                  },
                ]}
              >
                {item.label}
              </Text>
            </Pressable>
          );
        })}
      </LiquidGlassSurface>
    </View>
  );
}

export const DOCK_RESERVED_HEIGHT = 90;

const styles = StyleSheet.create({
  dockWrapper: {
    position: 'absolute',
    left: 0,
    right: 0,
    alignItems: 'center',
    zIndex: 40,
  },
  dockInner: {
    flexDirection: 'row',
    alignItems: 'center',
    padding: 5,
  },
  activePill: {
    position: 'absolute',
    left: 5,
    top: 5,
    bottom: 5,
    width: ITEM_WIDTH,
    borderRadius: Radii.pill,
  },
  tabItem: {
    width: ITEM_WIDTH,
    height: 52,
    alignItems: 'center',
    justifyContent: 'center',
    gap: 2,
  },
  iconBox: {
    position: 'relative',
  },
  badge: {
    position: 'absolute',
    top: -4,
    right: -12,
    minWidth: 17,
    height: 17,
    borderRadius: 9,
    paddingHorizontal: 4,
    alignItems: 'center',
    justifyContent: 'center',
  },
  badgeText: {
    color: '#FFFFFF',
    fontSize: 10,
    fontWeight: '700',
    ...Typography.tabular,
  },
  label: {
    fontSize: 11,
  },
});
