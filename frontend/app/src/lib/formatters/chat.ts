import type { AssistantSchedule, AssistantStatus, Message, ReasoningEffort } from '@/lib/types/api';

export function formatRelativeTime(iso?: string | null): string {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';

  const now = new Date();
  const sameDay =
    date.getFullYear() === now.getFullYear() &&
    date.getMonth() === now.getMonth() &&
    date.getDate() === now.getDate();

  if (sameDay) {
    return `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`;
  }

  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);
  const isYesterday =
    date.getFullYear() === yesterday.getFullYear() &&
    date.getMonth() === yesterday.getMonth() &&
    date.getDate() === yesterday.getDate();

  if (isYesterday) {
    return '昨天';
  }

  if (date.getFullYear() === now.getFullYear()) {
    return `${date.getMonth() + 1}/${date.getDate()}`;
  }

  return `${date.getFullYear()}/${date.getMonth() + 1}/${date.getDate()}`;
}

export function formatClockTime(iso?: string | null): string {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';
  return `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`;
}

const CHAT_TIMESTAMP_GAP_MS = 5 * 60 * 1000;

export function formatChatTimestamp(iso?: string | null): string {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';

  const clock = formatClockTime(iso);
  const now = new Date();
  const sameDay =
    date.getFullYear() === now.getFullYear() &&
    date.getMonth() === now.getMonth() &&
    date.getDate() === now.getDate();
  if (sameDay) return clock;

  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);
  const isYesterday =
    date.getFullYear() === yesterday.getFullYear() &&
    date.getMonth() === yesterday.getMonth() &&
    date.getDate() === yesterday.getDate();
  if (isYesterday) return `昨天 ${clock}`;

  if (date.getFullYear() === now.getFullYear()) {
    return `${date.getMonth() + 1}月${date.getDate()}日 ${clock}`;
  }

  return `${date.getFullYear()}年${date.getMonth() + 1}月${date.getDate()}日 ${clock}`;
}

export function shouldShowChatTimestamp(
  currentIso?: string | null,
  previousIso?: string | null,
): boolean {
  if (!currentIso) return false;
  const current = new Date(currentIso);
  if (Number.isNaN(current.getTime())) return false;

  if (!previousIso) return true;
  const previous = new Date(previousIso);
  if (Number.isNaN(previous.getTime())) return true;

  const sameDay =
    current.getFullYear() === previous.getFullYear() &&
    current.getMonth() === previous.getMonth() &&
    current.getDate() === previous.getDate();
  if (!sameDay) return true;

  return current.getTime() - previous.getTime() >= CHAT_TIMESTAMP_GAP_MS;
}

export function formatAssistantLiveStatus(
  status?: AssistantStatus,
  activeToolName?: string | null,
): string {
  if (activeToolName) {
    if (activeToolName === 'web_search' || activeToolName === 'web_extract') {
      return '正在查资料…';
    }
    if (activeToolName.startsWith('schedule_')) {
      return '正在安排提醒…';
    }
    if (activeToolName.startsWith('sandbox_')) {
      return '正在处理任务…';
    }
    if (activeToolName.startsWith('mcp_')) {
      return '正在使用外部扩展…';
    }
    if (activeToolName === 'send_message') {
      return '正在输入…';
    }
    return '正在处理…';
  }

  switch (status) {
    case 'typing':
      return '正在输入…';
    case 'running_tool':
      return '正在处理…';
    case 'compacting':
      return '整理对话中…';
    default:
      return '';
  }
}

export function formatMessagePreview(msg?: Message | null): string {
  if (!msg) return '打个招呼开始聊天';
  if (msg.parts?.some((p) => p.type === 'context_boundary')) {
    return '打个招呼开始聊天';
  }
  const text = msg.content_text?.trim();
  if (text) return text;
  if (msg.parts?.some((p) => p.type === 'image')) return '[图片]';
  if (msg.parts?.some((p) => p.type === 'file')) return '[文件]';
  return '新消息';
}

export type ThinkingStyle = 'fast' | 'balanced' | 'deep';

export const THINKING_STYLE_OPTIONS: readonly { value: ThinkingStyle; label: string }[] = [
  { value: 'fast', label: '轻快' },
  { value: 'balanced', label: '均衡' },
  { value: 'deep', label: '深度' },
];

export function effortToThinkingStyle(effort?: ReasoningEffort): ThinkingStyle {
  if (effort === 'none' || effort === 'low') return 'fast';
  if (effort === 'high' || effort === 'xhigh' || effort === 'max') return 'deep';
  return 'balanced';
}

export function thinkingStyleToEffort(style: ThinkingStyle): ReasoningEffort {
  if (style === 'fast') return 'low';
  if (style === 'deep') return 'high';
  return 'medium';
}

const WEEKDAY_LABELS = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];

export type ScheduleFrequency = 'daily' | 'weekly' | 'monthly' | 'interval' | 'once';

export interface SchedulePreset {
  id: string;
  label: string;
  name: string;
  prompt: string;
  frequency: ScheduleFrequency;
  hour: number;
  minute: number;
  weekdays?: number[];
}

export const SCHEDULE_PRESETS: readonly SchedulePreset[] = [
  {
    id: 'morning-brief',
    label: '每日早报 08:30',
    name: '每日早报',
    prompt: '帮我整理今天值得关注的重点新闻与天气提醒，简洁发给我。',
    frequency: 'daily',
    hour: 8,
    minute: 30,
  },
  {
    id: 'noon-check',
    label: '午间小休 12:00',
    name: '午间小休',
    prompt: '提醒我按时吃午饭、起身走动放松一下。',
    frequency: 'weekly',
    hour: 12,
    minute: 0,
    weekdays: [1, 2, 3, 4, 5],
  },
  {
    id: 'night-review',
    label: '晚间复盘 21:00',
    name: '晚间复盘',
    prompt: '问问我今天完成了哪些事，陪我花两分钟整理明天的重点待办。',
    frequency: 'daily',
    hour: 21,
    minute: 0,
  },
];

export function toDateKey(date: Date): string {
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, '0');
  const d = String(date.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

export function parseDateKey(key?: string | null): Date | null {
  if (!key) return null;
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(key.trim());
  if (!match) return null;
  const parsed = new Date(Number(match[1]), Number(match[2]) - 1, Number(match[3]));
  return Number.isNaN(parsed.getTime()) ? null : parsed;
}

export function formatChineseDate(date: Date): string {
  const now = new Date();
  const sameYear = date.getFullYear() === now.getFullYear();
  const weekday = WEEKDAY_LABELS[date.getDay()] ?? '';
  const base = `${date.getMonth() + 1}月${date.getDate()}日`;
  return sameYear ? `${base} ${weekday}` : `${date.getFullYear()}年${base} ${weekday}`;
}

export function formatIntervalLabel(minutes: number): string {
  const total = Math.max(1, Math.floor(minutes));
  if (total % 60 === 0) {
    return `${total / 60} 小时`;
  }
  if (total > 60) {
    return `${Math.floor(total / 60)} 小时 ${total % 60} 分钟`;
  }
  return `${total} 分钟`;
}

export function buildCronExpression(
  frequency: Exclude<ScheduleFrequency, 'once' | 'interval'>,
  hour: number,
  minute: number,
  weekdays: number[],
  dayOfMonth: number,
): string {
  const m = Math.max(0, Math.min(59, Math.floor(minute)));
  const h = Math.max(0, Math.min(23, Math.floor(hour)));

  if (frequency === 'daily') {
    return `${m} ${h} * * *`;
  }
  if (frequency === 'weekly') {
    const days = weekdays.length > 0 ? [...new Set(weekdays)].sort((a, b) => a - b) : [1];
    return `${m} ${h} * * ${days.join(',')}`;
  }
  const dom = Math.max(1, Math.min(31, Math.floor(dayOfMonth)));
  return `${m} ${h} ${dom} * *`;
}

export function doesScheduleFireOnDate(sched: AssistantSchedule, date: Date): boolean {
  if (sched.schedule_type === 'interval') {
    return true;
  }
  if (sched.schedule_type === 'once') {
    if (!sched.run_at) return false;
    const target = new Date(sched.run_at);
    if (Number.isNaN(target.getTime())) return false;
    return toDateKey(target) === toDateKey(date);
  }

  const parsed = parseCronToPicker(sched.cron_expr);
  if (parsed.frequency === 'daily') {
    return true;
  }
  if (parsed.frequency === 'weekly') {
    return parsed.weekdays.includes(date.getDay());
  }
  return parsed.dayOfMonth === date.getDate();
}

export function formatScheduleHuman(sched: AssistantSchedule): string {
  if (sched.schedule_type === 'interval') {
    return `每 ${formatIntervalLabel(sched.interval_minutes ?? 10)}`;
  }
  if (sched.schedule_type === 'once') {
    if (!sched.run_at) return '单次提醒';
    const d = new Date(sched.run_at);
    if (Number.isNaN(d.getTime())) return '单次提醒';
    return `${d.getMonth() + 1}月${d.getDate()}日 ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')} 单次`;
  }

  const expr = (sched.cron_expr ?? '').trim();
  const parts = expr.split(/\s+/);
  if (parts.length !== 5) {
    return '周期提醒';
  }
  const [minRaw, hourRaw, dom, , dow] = parts;
  const minNum = Number(minRaw);
  const hourNum = Number(hourRaw);
  if (Number.isNaN(minNum) || Number.isNaN(hourNum)) {
    return '周期提醒';
  }
  const hhmm = `${String(hourNum).padStart(2, '0')}:${String(minNum).padStart(2, '0')}`;

  if (dom === '*' && dow === '*') {
    return `每天 ${hhmm}`;
  }
  if (dom === '*' && dow !== '*') {
    const names = dow
      .split(',')
      .map((s) => {
        const idx = Number(s);
        return idx === 7 ? WEEKDAY_LABELS[0] : (WEEKDAY_LABELS[idx] ?? '');
      })
      .filter(Boolean);
    if (names.length === 5 && !names.includes('周六') && !names.includes('周日')) {
      return `工作日 ${hhmm}`;
    }
    return names.length > 0 ? `每${names.join('、')} ${hhmm}` : `每周 ${hhmm}`;
  }
  if (dom !== '*' && dow === '*') {
    return `每月 ${dom} 日 ${hhmm}`;
  }
  return `周期 ${hhmm}`;
}

export function parseCronToPicker(expr?: string): {
  frequency: Exclude<ScheduleFrequency, 'once'>;
  hour: number;
  minute: number;
  weekdays: number[];
  dayOfMonth: number;
} {
  const parts = (expr ?? '').trim().split(/\s+/);
  if (parts.length !== 5) {
    return { frequency: 'daily', hour: 9, minute: 0, weekdays: [1, 2, 3, 4, 5], dayOfMonth: 1 };
  }
  const minute = Number.isNaN(Number(parts[0])) ? 0 : Number(parts[0]);
  const hour = Number.isNaN(Number(parts[1])) ? 9 : Number(parts[1]);
  const dom = parts[2];
  const dow = parts[4];

  if (dom !== '*' && !Number.isNaN(Number(dom))) {
    return {
      frequency: 'monthly',
      hour,
      minute,
      weekdays: [1, 2, 3, 4, 5],
      dayOfMonth: Math.max(1, Math.min(31, Number(dom))),
    };
  }
  if (dow !== '*') {
    const days = dow
      .split(',')
      .map((s) => (Number(s) === 7 ? 0 : Number(s)))
      .filter((n) => !Number.isNaN(n) && n >= 0 && n <= 6);
    return {
      frequency: 'weekly',
      hour,
      minute,
      weekdays: days.length > 0 ? days : [1],
      dayOfMonth: 1,
    };
  }
  return { frequency: 'daily', hour, minute, weekdays: [1, 2, 3, 4, 5], dayOfMonth: 1 };
}
