import {
  addDays,
  addMonths,
  addWeeks,
  endOfMonth,
  endOfWeek,
  format,
  startOfMonth,
  startOfWeek,
} from 'date-fns';
import { ru } from 'date-fns/locale';
import type { View } from './types';

export const isoDate = (date: Date) => format(date, 'yyyy-MM-dd');

export function viewRange(anchor: Date, view: View) {
  if (view === 'day') return { from: isoDate(anchor), to: isoDate(anchor) };
  if (view === 'week') {
    return {
      from: isoDate(startOfWeek(anchor, { weekStartsOn: 1 })),
      to: isoDate(endOfWeek(anchor, { weekStartsOn: 1 })),
    };
  }
  return {
    from: isoDate(startOfWeek(startOfMonth(anchor), { weekStartsOn: 1 })),
    to: isoDate(endOfWeek(endOfMonth(anchor), { weekStartsOn: 1 })),
  };
}

export function moveAnchor(anchor: Date, view: View, direction: number) {
  if (view === 'day') return addDays(anchor, direction);
  if (view === 'week') return addWeeks(anchor, direction);
  return addMonths(anchor, direction);
}

export function viewTitle(anchor: Date, view: View) {
  if (view === 'day') return format(anchor, 'd MMMM, EEEE', { locale: ru });
  if (view === 'week') {
    const from = startOfWeek(anchor, { weekStartsOn: 1 });
    const to = endOfWeek(anchor, { weekStartsOn: 1 });
    return `${format(from, 'd MMM', { locale: ru })} — ${format(to, 'd MMM yyyy', { locale: ru })}`;
  }
  return format(anchor, 'LLLL yyyy', { locale: ru });
}

export const monthDays = (anchor: Date) => {
  const start = startOfWeek(startOfMonth(anchor), { weekStartsOn: 1 });
  return Array.from({ length: 42 }, (_, index) => addDays(start, index));
};

export const weekDays = (anchor: Date) => {
  const start = startOfWeek(anchor, { weekStartsOn: 1 });
  return Array.from({ length: 7 }, (_, index) => addDays(start, index));
};

// Represent a family calendar date as local noon for date-fns calendar arithmetic.
export function familyToday(timezone: string, now = new Date()) {
  let formatter: Intl.DateTimeFormat;
  try {
    formatter = new Intl.DateTimeFormat('en-US', {
      timeZone: timezone, year: 'numeric', month: 'numeric', day: 'numeric',
    });
  } catch {
    // Older browsers may lack a timezone accepted by the server.
    return new Date(now.getFullYear(), now.getMonth(), now.getDate(), 12);
  }
  const parts = formatter.formatToParts(now);
  const number = (key: string) => Number(parts.find(p => p.type === key)?.value);
  return new Date(number('year'), number('month') - 1, number('day'), 12);
}
