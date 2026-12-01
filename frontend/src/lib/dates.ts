import type { DateContext } from '../types';

const WEEKDAYS = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'];

const pad = (n: number) => String(n).padStart(2, '0');

export function toIsoDate(d: Date): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export function parseIsoDate(iso: string): Date | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso);
  if (!m) return null;
  return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
}

export function addDays(iso: string, n: number): string {
  const d = parseIsoDate(iso);
  if (!d) return iso;
  d.setDate(d.getDate() + n);
  return toIsoDate(d);
}

export function localDateContext(): DateContext {
  const now = new Date();
  const tomorrow = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
  return { today: toIsoDate(now), tomorrow: toIsoDate(tomorrow) };
}

/** 12月1日 */
export function formatMonthDay(iso: string): string {
  const d = parseIsoDate(iso);
  return d ? `${d.getMonth() + 1}月${d.getDate()}日` : iso;
}

/** 周一 */
export function formatWeekday(iso: string): string {
  const d = parseIsoDate(iso);
  return d ? WEEKDAYS[d.getDay()] : '';
}

/** 今日 / 明日 / 昨日, or null for other dates */
export function relativeDayName(iso: string, dates: DateContext): string | null {
  if (iso === dates.today) return '今日';
  if (iso === dates.tomorrow) return '明日';
  if (iso === addDays(dates.today, -1)) return '昨日';
  return null;
}

/** 今日 / 明日 / 昨日 / 12月3日 */
export function dayTitle(iso: string, dates: DateContext): string {
  return relativeDayName(iso, dates) ?? formatMonthDay(iso);
}

/** 09:41 */
export function formatClock(ts: string | undefined): string {
  if (!ts) return '';
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return '';
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** 1:24 */
export function formatElapsed(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${Math.floor(s / 60)}:${pad(s % 60)}`;
}
