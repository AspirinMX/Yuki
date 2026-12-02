import { Platform } from 'react-native';

export type ColorMode = 'light' | 'dark';
export type ThemePreference = 'system' | 'light' | 'dark';

export interface AppPalette {
  mode: ColorMode;
  // 背景氛围微光渐变（供液态玻璃背后折射出层次）
  ambientGradient: readonly [string, string, string];
  ambientOrbPrimary: string;
  ambientOrbSecondary: string;
  canvasBase: string;
  // 文本层级
  text: string;
  textSecondary: string;
  textTertiary: string;
  textInverse: string;
  // 苹果核心语义强调色
  accent: string;
  accentSoft: string;
  accentGradient: readonly [string, string];
  success: string;
  successSoft: string;
  warning: string;
  warningSoft: string;
  danger: string;
  dangerSoft: string;
  purple: string;
  purpleSoft: string;
  // 液态玻璃材质层（Android 三层光学渲染 + iOS 兜底）
  glassIslandTint: string;
  glassBentoTint: string;
  glassChipTint: string;
  glassSheetTint: string;
  glassBorderTop: string;
  glassBorderMid: string;
  glassBorderBottom: string;
  glassInnerHighlight: string;
  glassShadow: string;
  // 聊天气泡
  bubbleMineBg: string;
  bubbleMineBgEnd: string;
  bubbleMineText: string;
  bubblePeerBg: string;
  bubblePeerBorder: string;
  bubblePeerText: string;
  // 输入与分割
  inputBg: string;
  inputBorder: string;
  divider: string;
}

export const PALETTES: Record<ColorMode, AppPalette> = {
  light: {
    mode: 'light',
    ambientGradient: ['#EEF4FF', '#F6F7FB', '#F3F0FF'],
    ambientOrbPrimary: 'rgba(10, 132, 255, 0.14)',
    ambientOrbSecondary: 'rgba(175, 82, 222, 0.11)',
    canvasBase: '#F2F5FA',
    text: '#111827',
    textSecondary: '#5B6475',
    textTertiary: '#8E96A5',
    textInverse: '#FFFFFF',
    accent: '#007AFF',
    accentSoft: 'rgba(0, 122, 255, 0.12)',
    accentGradient: ['#0A84FF', '#0066EE'],
    success: '#24B45B',
    successSoft: 'rgba(36, 180, 91, 0.13)',
    warning: '#F59E0B',
    warningSoft: 'rgba(245, 158, 11, 0.14)',
    danger: '#FF3B30',
    dangerSoft: 'rgba(255, 59, 48, 0.12)',
    purple: '#AF52DE',
    purpleSoft: 'rgba(175, 82, 222, 0.13)',
    glassIslandTint: 'rgba(255, 255, 255, 0.72)',
    glassBentoTint: 'rgba(255, 255, 255, 0.66)',
    glassChipTint: 'rgba(255, 255, 255, 0.58)',
    glassSheetTint: 'rgba(250, 252, 255, 0.88)',
    glassBorderTop: 'rgba(255, 255, 255, 0.92)',
    glassBorderMid: 'rgba(255, 255, 255, 0.38)',
    glassBorderBottom: 'rgba(15, 23, 42, 0.08)',
    glassInnerHighlight: 'rgba(255, 255, 255, 0.55)',
    glassShadow: 'rgba(15, 23, 42, 0.10)',
    bubbleMineBg: '#0A84FF',
    bubbleMineBgEnd: '#006AE6',
    bubbleMineText: '#FFFFFF',
    bubblePeerBg: 'rgba(255, 255, 255, 0.84)',
    bubblePeerBorder: 'rgba(255, 255, 255, 0.92)',
    bubblePeerText: '#111827',
    inputBg: 'rgba(255, 255, 255, 0.78)',
    inputBorder: 'rgba(15, 23, 42, 0.08)',
    divider: 'rgba(15, 23, 42, 0.07)',
  },
  dark: {
    mode: 'dark',
    ambientGradient: ['#0A0E1A', '#0E1322', '#141124'],
    ambientOrbPrimary: 'rgba(10, 132, 255, 0.22)',
    ambientOrbSecondary: 'rgba(191, 90, 242, 0.16)',
    canvasBase: '#0A0E1A',
    text: '#F8FAFC',
    textSecondary: '#9CA6BA',
    textTertiary: '#6B758A',
    textInverse: '#FFFFFF',
    accent: '#0A84FF',
    accentSoft: 'rgba(10, 132, 255, 0.20)',
    accentGradient: ['#1C92FF', '#006BE6'],
    success: '#30D158',
    successSoft: 'rgba(48, 209, 88, 0.18)',
    warning: '#FF9F0A',
    warningSoft: 'rgba(255, 159, 10, 0.18)',
    danger: '#FF453A',
    dangerSoft: 'rgba(255, 69, 58, 0.18)',
    purple: '#BF5AF2',
    purpleSoft: 'rgba(191, 90, 242, 0.20)',
    glassIslandTint: 'rgba(26, 32, 46, 0.72)',
    glassBentoTint: 'rgba(28, 34, 48, 0.64)',
    glassChipTint: 'rgba(34, 41, 58, 0.56)',
    glassSheetTint: 'rgba(22, 27, 40, 0.90)',
    glassBorderTop: 'rgba(255, 255, 255, 0.26)',
    glassBorderMid: 'rgba(255, 255, 255, 0.10)',
    glassBorderBottom: 'rgba(255, 255, 255, 0.05)',
    glassInnerHighlight: 'rgba(255, 255, 255, 0.14)',
    glassShadow: 'rgba(0, 0, 0, 0.42)',
    bubbleMineBg: '#0A84FF',
    bubbleMineBgEnd: '#0066D6',
    bubbleMineText: '#FFFFFF',
    bubblePeerBg: 'rgba(34, 41, 58, 0.86)',
    bubblePeerBorder: 'rgba(255, 255, 255, 0.14)',
    bubblePeerText: '#F8FAFC',
    inputBg: 'rgba(30, 37, 52, 0.76)',
    inputBorder: 'rgba(255, 255, 255, 0.12)',
    divider: 'rgba(255, 255, 255, 0.08)',
  },
};

export const Radii = {
  xs: 10,
  inner: 12, // 同心圆角：bento(26) - padding(14) = 12
  md: 18,
  bubble: 20,
  bento: 26,
  island: 30,
  pill: 9999,
} as const;

export const Space = {
  xs: 4,
  sm: 8,
  md: 12,
  lg: 16,
  xl: 20,
  xxl: 28,
} as const;

export const Typography = {
  fontSans: Platform.select({ ios: 'system-ui', default: undefined }),
  fontRounded: Platform.select({ ios: 'ui-rounded', default: undefined }),
  tabular: { fontVariant: ['tabular-nums'] as ['tabular-nums'] },
} as const;

export const AVATAR_GRADIENTS: readonly (readonly [string, string])[] = [
  ['#4FACFE', '#007AFF'],
  ['#A18CD1', '#7B61FF'],
  ['#43E97B', '#24B45B'],
  ['#FF9A9E', '#FF5E62'],
  ['#F6D365', '#FF9F0A'],
  ['#5EE7DF', '#30B0C7'],
];

export function pickAvatarGradient(seed: string): readonly [string, string] {
  let hash = 0;
  for (let i = 0; i < seed.length; i += 1) {
    hash = (hash * 31 + seed.charCodeAt(i)) >>> 0;
  }
  return AVATAR_GRADIENTS[hash % AVATAR_GRADIENTS.length];
}
