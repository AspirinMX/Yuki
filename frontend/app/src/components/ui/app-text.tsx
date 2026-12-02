import {
  Platform,
  StyleSheet,
  Text as RNText,
  type StyleProp,
  type TextProps,
  type TextStyle,
} from 'react-native';

const ANDROID_REGULAR: TextStyle = {
  fontFamily: 'sans-serif',
  fontWeight: 'normal',
  includeFontPadding: false,
};

const ANDROID_MEDIUM: TextStyle = {
  fontFamily: 'sans-serif-medium',
  fontWeight: 'normal',
  includeFontPadding: false,
};

const ANDROID_BOLD: TextStyle = {
  fontFamily: 'sans-serif',
  fontWeight: 'bold',
  includeFontPadding: false,
};

const ANDROID_CUSTOM_FONT_PAD: TextStyle = {
  includeFontPadding: false,
};

function resolveAndroidFontPatch(style: StyleProp<TextStyle>): TextStyle {
  const flat = StyleSheet.flatten(style);
  if (flat?.fontFamily) {
    return ANDROID_CUSTOM_FONT_PAD;
  }
  const w = flat?.fontWeight;
  if (w === '500' || w === '600' || w === 500 || w === 600) {
    return ANDROID_MEDIUM;
  }
  if (
    w === 'bold' ||
    w === '700' ||
    w === '800' ||
    w === '900' ||
    w === 700 ||
    w === 800 ||
    w === 900
  ) {
    return ANDROID_BOLD;
  }
  return ANDROID_REGULAR;
}

/**
 * 统一跨平台文本原语（彻底规避小米 HyperOS / MIUI 等国产 ROM 的字体测量异常）：
 *
 * 1. **统一测量与渲染字体族**：RN 0.88 Fabric 在未指定 `fontFamily` 时使用 `Typeface.DEFAULT`
 *    及动态可变字重测量，而 HyperOS / MIUI 绘制阶段应用 MiSans 可变字形与全局字重，导致测得宽度偏窄、
 *    尾部字符被截断或异常换行；显式映射 `sans-serif` / `sans-serif-medium` + `normal`/`bold`，
 *    确保 `TextLayoutManager` 与 `ReactTextView` 通过 `ReactFontManager` 使用完全一致的缓存 `Typeface`。
 * 2. **消除 ROM 纵向留白偏差**：统一 `includeFontPadding: false`，使圆按钮、日历数字与胶囊严格居中。
 * 3. **贪心换行策略**：默认 `textBreakStrategy="simple"`，避免 `highQuality` 与 CJK 可变字宽冲突。
 * 4. **系统字号上限保护**：默认 `maxFontSizeMultiplier={1.2}`，防止系统大字体挤破固定高度胶囊。
 */
export function AppText({
  style,
  textBreakStrategy,
  maxFontSizeMultiplier,
  ...rest
}: TextProps) {
  if (Platform.OS === 'android') {
    const patch = resolveAndroidFontPatch(style);
    return (
      <RNText
        {...rest}
        textBreakStrategy={textBreakStrategy ?? 'simple'}
        maxFontSizeMultiplier={maxFontSizeMultiplier ?? 1.2}
        style={[style, patch]}
      />
    );
  }

  return (
    <RNText
      {...rest}
      textBreakStrategy={textBreakStrategy}
      maxFontSizeMultiplier={maxFontSizeMultiplier ?? 1.25}
      style={style}
    />
  );
}

/**
 * 供 TextInput 复用的 Android HyperOS 字体标准化样式。
 */
export const ANDROID_INPUT_FONT_STYLE: TextStyle | undefined = Platform.select({
  android: ANDROID_REGULAR,
  default: undefined,
});
