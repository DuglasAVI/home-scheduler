import { describe, expect, it } from 'vitest';
import { familyToday, isoDate, monthDays, moveAnchor, viewRange, weekDays } from './dates';

describe('calendar date ranges', () => {
  const monday = new Date(2026, 11, 14, 12);

  it('uses Monday as the first day of the week', () => {
    expect(weekDays(monday)).toHaveLength(7);
    expect(isoDate(weekDays(monday)[0])).toBe('2026-12-14');
    expect(isoDate(weekDays(monday)[6])).toBe('2026-12-20');
    expect(viewRange(monday, 'week')).toEqual({ from: '2026-12-14', to: '2026-12-20' });
  });

  it('builds a six-week month without UTC date shifts', () => {
    expect(monthDays(monday)).toHaveLength(42);
    expect(viewRange(monday, 'day')).toEqual({ from: '2026-12-14', to: '2026-12-14' });
  });

  it('moves by the selected period', () => {
    expect(isoDate(moveAnchor(monday, 'day', 1))).toBe('2026-12-15');
    expect(isoDate(moveAnchor(monday, 'week', -1))).toBe('2026-12-07');
    expect(moveAnchor(monday, 'month', 1).getMonth()).toBe(0);
  });
});

it('uses the family day across midnight and year boundaries', () => {
  const instant = new Date('2026-12-31T22:15:00Z');
  expect(isoDate(familyToday('Europe/Moscow', instant))).toBe('2027-01-01');
  expect(isoDate(familyToday('America/New_York', instant))).toBe('2026-12-31');
});

it('falls back to the device day for unsupported zones', () => {
  const now = new Date(2026, 11, 12);
  expect(isoDate(familyToday('Local', now))).toBe(isoDate(now));
});
