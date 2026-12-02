import { BlurTargetView } from 'expo-blur';
import { LinearGradient } from 'expo-linear-gradient';
import {
  createContext,
  useContext,
  useRef,
  type ComponentRef,
  type ReactNode,
  type RefObject,
} from 'react';
import { StyleSheet, View } from 'react-native';
import { useAppTheme } from '@/theme/theme-provider';

type BlurTargetRef = RefObject<ComponentRef<typeof View> | null>;

const GlassTargetContext = createContext<BlurTargetRef | null>(null);

export function useGlassTarget(): BlurTargetRef | null {
  return useContext(GlassTargetContext);
}

interface GlassStageProps {
  /** 置于 BlurTargetView 内部的滚动内容（会被上方悬浮液态玻璃实时模糊折射） */
  children: ReactNode;
  /** 置于 BlurTargetView 之上的悬浮岛屿层（顶部导航岛、灵动岛、底部悬浮导航、悬浮输入岛等） */
  overlay?: ReactNode;
}

export function GlassStage({ children, overlay }: GlassStageProps) {
  const { palette } = useAppTheme();
  const targetRef = useRef<ComponentRef<typeof View>>(null);

  return (
    <GlassTargetContext.Provider value={targetRef}>
      <View style={[styles.root, { backgroundColor: palette.canvasBase }]}>
        <BlurTargetView ref={targetRef} style={styles.stage}>
          <LinearGradient
            colors={[...palette.ambientGradient]}
            start={{ x: 0, y: 0 }}
            end={{ x: 1, y: 1 }}
            style={StyleSheet.absoluteFill}
            pointerEvents="none"
          />
          <View
            pointerEvents="none"
            style={[
              styles.orbPrimary,
              { backgroundColor: palette.ambientOrbPrimary },
            ]}
          />
          <View
            pointerEvents="none"
            style={[
              styles.orbSecondary,
              { backgroundColor: palette.ambientOrbSecondary },
            ]}
          />
          {children}
        </BlurTargetView>

        {overlay ? (
          <View style={StyleSheet.absoluteFill} pointerEvents="box-none">
            {overlay}
          </View>
        ) : null}
      </View>
    </GlassTargetContext.Provider>
  );
}

const styles = StyleSheet.create({
  root: {
    flex: 1,
  },
  stage: {
    flex: 1,
  },
  orbPrimary: {
    position: 'absolute',
    top: -110,
    right: -70,
    width: 300,
    height: 300,
    borderRadius: 150,
  },
  orbSecondary: {
    position: 'absolute',
    bottom: 60,
    left: -90,
    width: 280,
    height: 280,
    borderRadius: 140,
  },
});
