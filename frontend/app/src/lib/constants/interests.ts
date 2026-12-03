import type { AppIconName } from '@/components/ui/app-icon';
import type { InterestTopic } from '@/lib/types/api';
import type { AppPalette } from '@/theme/tokens';

export interface InterestCardItem {
  id: string;
  label: string;
  subtitle: string;
  icon: AppIconName;
  tone: 'accent' | 'purple' | 'success' | 'warning' | 'danger';
}

const VALID_ICONS: ReadonlySet<string> = new Set<AppIconName>([
  'sparkles',
  'code',
  'phone',
  'trending',
  'flame',
  'game',
  'film',
  'planet',
  'cafe',
]);

const TONE_BY_ID: Record<string, InterestCardItem['tone']> = {
  tech_ai: 'accent',
  dev_code: 'purple',
  digital: 'accent',
  finance: 'warning',
  social: 'danger',
  acg_gaming: 'purple',
  movies_culture: 'warning',
  science: 'success',
  lifestyle: 'success',
};

export const DEFAULT_INTEREST_CARDS: readonly InterestCardItem[] = [
  {
    id: 'tech_ai',
    label: 'AI 与科技',
    subtitle: '前沿模型、科技动态与产品',
    icon: 'sparkles',
    tone: 'accent',
  },
  {
    id: 'dev_code',
    label: '编程与开源',
    subtitle: 'GitHub 热门、极客社区',
    icon: 'code',
    tone: 'purple',
  },
  {
    id: 'digital',
    label: '数码硬件',
    subtitle: '手机、效率工具与好物',
    icon: 'phone',
    tone: 'accent',
  },
  {
    id: 'finance',
    label: '财经与商业',
    subtitle: '市场快讯、创投与经济',
    icon: 'trending',
    tone: 'warning',
  },
  {
    id: 'social',
    label: '社会与热榜',
    subtitle: '大家正在讨论的新鲜事',
    icon: 'flame',
    tone: 'danger',
  },
  {
    id: 'acg_gaming',
    label: '游戏与二次元',
    subtitle: '主机、PC、B站热门',
    icon: 'game',
    tone: 'purple',
  },
  {
    id: 'movies_culture',
    label: '影视与书单',
    subtitle: '高分电影、剧集与热议',
    icon: 'film',
    tone: 'warning',
  },
  {
    id: 'science',
    label: '科学探索',
    subtitle: '奇闻趣事、天文与新知',
    icon: 'planet',
    tone: 'success',
  },
  {
    id: 'lifestyle',
    label: '效率与生活',
    subtitle: '实用技巧、日常灵感',
    icon: 'cafe',
    tone: 'success',
  },
];

export function mergeServerInterests(remote?: InterestTopic[] | null): InterestCardItem[] {
  if (!remote || remote.length === 0) {
    return [...DEFAULT_INTEREST_CARDS];
  }
  return remote.map((item) => ({
    id: item.id,
    label: item.label,
    subtitle: item.subtitle,
    icon: VALID_ICONS.has(item.icon) ? (item.icon as AppIconName) : 'sparkles',
    tone: TONE_BY_ID[item.id] ?? 'accent',
  }));
}

export function resolveInterestColors(
  palette: AppPalette,
  tone: InterestCardItem['tone'],
): { solid: string; soft: string } {
  switch (tone) {
    case 'purple':
      return { solid: palette.purple, soft: palette.purpleSoft };
    case 'success':
      return { solid: palette.success, soft: palette.successSoft };
    case 'warning':
      return { solid: palette.warning, soft: palette.warningSoft };
    case 'danger':
      return { solid: palette.danger, soft: palette.dangerSoft };
    default:
      return { solid: palette.accent, soft: palette.accentSoft };
  }
}
