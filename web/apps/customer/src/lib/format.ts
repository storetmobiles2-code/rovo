import { formatTime } from '@rovo/utils';

/** "19:30" (restaurant local time, IST) → "7:30 pm" in the UI language. */
export function formatClock(hhmm: string, lang: string): string {
  if (!/^\d{2}:\d{2}$/.test(hhmm)) return hhmm;
  return formatTime(new Date(`2026-01-01T${hhmm}:00+05:30`), lang);
}
