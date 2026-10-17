export function calendarDate(year: number, month: number, day: number): string {
  return `${String(year).padStart(4, '0')}-${String(month + 1).padStart(2, '0')}-${String(day).padStart(2, '0')}`;
}

export function daysInMonth(year: number, month: number): number {
  const date = new Date(0);
  date.setUTCFullYear(year, month + 1, 0);
  return date.getUTCDate();
}

export function firstWeekday(year: number, month: number): number {
  const date = new Date(0);
  date.setUTCFullYear(year, month, 1);
  return date.getUTCDay();
}

export function parseCalendarDate(value: string): { year: number; month: number; day: number } | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (!match) return null;
  const year = Number(match[1]);
  const month = Number(match[2]) - 1;
  const day = Number(match[3]);
  return year >= 1 && year <= 9999 && month >= 0 && month <= 11 && day >= 1 && day <= daysInMonth(year, month)
    ? { year, month, day } : null;
}

export function formatCalendarDate(value: string): string {
  const parsed = parseCalendarDate(value);
  if (!parsed) return '';
  const date = new Date(0);
  date.setUTCFullYear(parsed.year, parsed.month, parsed.day);
  return new Intl.DateTimeFormat(undefined, { year: 'numeric', month: 'short', day: 'numeric', timeZone: 'UTC' }).format(date);
}
