import type { ReactNode } from 'react';
import {
  KeyboardAvoidingView,
  Modal,
  Platform,
  Pressable,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import Animated, { FadeIn, FadeOut, ZoomIn } from 'react-native-reanimated';
import { JellyPressable } from '@/components/glass/jelly-pressable';
import { LiquidGlassSurface } from '@/components/glass/liquid-glass-surface';
import { useAppTheme } from '@/theme/theme-provider';
import { concentric, Radii } from '@/theme/tokens';

export const MODAL_PADDING = 16;
export const MODAL_INNER_RADIUS = concentric(Radii.modal, MODAL_PADDING);

interface GlassModalProps {
  visible: boolean;
  onClose: () => void;
  position?: 'center' | 'bottom';
  children: ReactNode;
}

export function GlassModal({
  visible,
  onClose,
  position = 'bottom',
  children,
}: GlassModalProps) {
  return (
    <Modal
      visible={visible}
      transparent
      animationType="none"
      statusBarTranslucent
      onRequestClose={onClose}
    >
      <KeyboardAvoidingView
        behavior={Platform.OS === 'ios' ? 'padding' : 'height'}
        style={[
          styles.backdrop,
          position === 'center' ? styles.alignCenter : styles.alignBottom,
        ]}
      >
        <Animated.View
          entering={FadeIn.duration(160)}
          exiting={FadeOut.duration(140)}
          style={styles.dimLayer}
        >
          <Pressable style={StyleSheet.absoluteFill} onPress={onClose} />
        </Animated.View>

        <Animated.View
          entering={ZoomIn.springify().damping(16).stiffness(280).mass(0.85)}
          style={position === 'center' ? styles.centerCardWrap : styles.bottomSheetWrap}
        >
          <LiquidGlassSurface
            variant="sheet"
            radius={Radii.modal}
            contentStyle={styles.sheetContent}
          >
            {children}
          </LiquidGlassSurface>
        </Animated.View>
      </KeyboardAvoidingView>
    </Modal>
  );
}

interface GlassConfirmModalProps {
  visible: boolean;
  title: string;
  message: string;
  confirmText?: string;
  cancelText?: string;
  danger?: boolean;
  loading?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

export function GlassConfirmModal({
  visible,
  title,
  message,
  confirmText = '确认',
  cancelText = '取消',
  danger = true,
  loading = false,
  onConfirm,
  onCancel,
}: GlassConfirmModalProps) {
  const { palette } = useAppTheme();

  return (
    <GlassModal visible={visible} onClose={onCancel} position="center">
      <Text style={[styles.confirmTitle, { color: palette.text }]}>{title}</Text>
      <Text style={[styles.confirmDesc, { color: palette.textSecondary }]}>{message}</Text>

      <View style={styles.confirmActions}>
        <JellyPressable onPress={onCancel} disabled={loading} style={styles.actionFlex}>
          <View style={[styles.actionBtn, { backgroundColor: palette.fillSubtle }]}>
            <Text style={[styles.actionBtnText, { color: palette.text }]}>{cancelText}</Text>
          </View>
        </JellyPressable>

        <JellyPressable
          onPress={onConfirm}
          disabled={loading}
          haptic="medium"
          style={styles.actionFlex}
        >
          <View
            style={[
              styles.actionBtn,
              { backgroundColor: danger ? palette.danger : palette.accent },
            ]}
          >
            <Text style={[styles.actionBtnText, { color: '#FFFFFF' }]}>
              {loading ? '处理中…' : confirmText}
            </Text>
          </View>
        </JellyPressable>
      </View>
    </GlassModal>
  );
}

const styles = StyleSheet.create({
  backdrop: {
    flex: 1,
    paddingHorizontal: 16,
  },
  alignCenter: {
    justifyContent: 'center',
    alignItems: 'center',
  },
  alignBottom: {
    justifyContent: 'flex-end',
    paddingBottom: 24,
  },
  dimLayer: {
    position: 'absolute',
    top: 0,
    right: 0,
    bottom: 0,
    left: 0,
    backgroundColor: 'rgba(8, 12, 22, 0.36)',
  },
  centerCardWrap: {
    width: '100%',
    maxWidth: 340,
  },
  bottomSheetWrap: {
    width: '100%',
    maxWidth: 520,
    alignSelf: 'center',
  },
  sheetContent: {
    padding: MODAL_PADDING,
  },
  confirmTitle: {
    fontSize: 18,
    fontWeight: '700',
    marginBottom: 8,
    textAlign: 'center',
  },
  confirmDesc: {
    fontSize: 14,
    lineHeight: 21,
    textAlign: 'center',
    marginBottom: 20,
  },
  confirmActions: {
    flexDirection: 'row',
    gap: 10,
  },
  actionFlex: {
    flex: 1,
  },
  actionBtn: {
    height: 46,
    borderRadius: MODAL_INNER_RADIUS,
    alignItems: 'center',
    justifyContent: 'center',
  },
  actionBtnText: {
    fontSize: 15,
    fontWeight: '600',
  },
});
