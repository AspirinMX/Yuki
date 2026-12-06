import { createInstance } from 'i18next';
import en from './locales/en.json';
import ja from './locales/ja.json';
import zhCN from './locales/zh-CN.json';
import zhTW from './locales/zh-TW.json';

export const APP_LANGUAGES = {
  en: 'English',
  ja: '日本語',
  'zh-CN': '简体中文',
  'zh-TW': '繁體中文',
} as const;

export type AppLanguage = keyof typeof APP_LANGUAGES;

export function isAppLanguage(value: string | null): value is AppLanguage {
  return value !== null && Object.hasOwn(APP_LANGUAGES, value);
}

export function resolveAppLanguage(locales: readonly string[]): AppLanguage {
  for (const tag of locales) {
    const [language, scriptOrRegion] = tag.toLowerCase().split('-');
    if (language === 'en' || language === 'ja') return language;
    if (language === 'zh') {
      return ['hant', 'tw', 'hk', 'mo'].includes(scriptOrRegion ?? '') ? 'zh-TW' : 'zh-CN';
    }
  }
  return 'en';
}

type CatalogKey = keyof typeof en;
type StripPlural<Key> = Key extends `${infer Base}_${'one' | 'other'}` ? Base : Key;
export type TranslationKey = StripPlural<CatalogKey>;

const catalogs: Record<AppLanguage, Record<CatalogKey, string>> = {
  en,
  ja,
  'zh-CN': zhCN,
  'zh-TW': zhTW,
};
export const appI18n = createInstance();

void appI18n.init({
  resources: {
    en: { translation: catalogs.en },
    ja: { translation: catalogs.ja },
    'zh-CN': { translation: catalogs['zh-CN'] },
    'zh-TW': { translation: catalogs['zh-TW'] },
  },
  lng: 'en',
  fallbackLng: 'en',
  supportedLngs: Object.keys(APP_LANGUAGES),
  load: 'currentOnly',
  keySeparator: false,
  initAsync: false,
  interpolation: { escapeValue: false },
});

export function getAppLanguage(): AppLanguage {
  const language = appI18n.resolvedLanguage ?? null;
  return isAppLanguage(language) ? language : 'en';
}

export function translate(key: TranslationKey, values?: Record<string, string | number>): string {
  return appI18n.t(key, values ?? {});
}
