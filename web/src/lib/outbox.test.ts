import { describe, expect, it } from 'vitest';
import { compose, localEntries, localHomes, requestFor, type Pending } from './outbox';

const user = { id: 8, username: 'test' };
const range = { from: '2026-12-01', to: '2026-12-31' };
const common = { owner: user.id, family: 7, id: -10, key: 'local', attempted: false, title: 'Хлеб', version: 1 };
const item: Pending = { ...common, kind: 'homes', home: 3, input: { title: 'Хлеб', categoryId: 0, planned: false } };
const event: Pending = { ...common, kind: 'entries', color: '#ffffff', author: 'test', input: {
  title: 'Занятие', notes: '', calendarId: 0, entryDate: '2026-12-14', endDate: '2026-12-14', version: 1,
  remindMinutes: null, startTime: '15:00', repeat: 'weekly', weekdays: [1, 3], until: '2026-12-21',
} };

describe('offline edits', () => {
  it('merges an unsent edit into the creation and cancels a purchase bought offline', () => {
    const moved = { ...item, input: { ...item.input!, planned: true } };
    expect(compose(moved, item)).toEqual(moved);
    expect(requestFor(moved)).toMatchObject({ method: 'POST', path: '/api/families/7/homes/3/items' });
    expect(compose({ ...moved, input: undefined }, moved)).toBeUndefined();
    const homes = [{ id: 3, main: true, name: 'Дом', archived: false, items: [] }];
    expect(localHomes(homes, [moved], 7, user)[0].items[0].planned).toBe(true);
    expect(localHomes(homes, [moved], 8, user)).toEqual(homes);
  });
  it('preserves optimistic locking for deletions and never rewrites an ambiguous request', () => {
    expect(requestFor({ ...item, id: 6, input: undefined, version: 4 })).toMatchObject({
      method: 'DELETE', path: '/api/families/7/homes/3/items/6/4',
    });
    expect(() => compose(item, { ...item, attempted: true })).toThrow();
  });
  it('previews a new weekly series, preserving detached dates when editing its title', () => {
    const series = localEntries([], [event], 7, user, range);
    expect(series.map(e => e.entryDate)).toEqual(['2026-12-14', '2026-12-16', '2026-12-21']);
    const edited = { ...event, input: { ...event.input!, title: 'Правка' } };
    expect(localEntries(series.slice(1), [edited], 7, user, range).map(e => e.title)).toEqual(['Правка', 'Правка']);
    expect(localEntries(series, [{ ...edited, error: 'conflict' }], 7, user, range)).toEqual(series);
  });
  it('removes just one occurrence and targets the original date on the server', () => {
    const series = localEntries([], [event], 7, user, range);
    const remove = { ...event, input: undefined, occurrence: '2026-12-16' };
    expect(localEntries(series, [remove], 7, user, range).map(e => e.entryDate)).toEqual(['2026-12-14', '2026-12-21']);
    expect(requestFor({ ...remove, id: 12 })).toMatchObject({
      method: 'DELETE', path: '/api/families/7/entries/12?version=1&occurrence=2026-12-16',
    });
  });
});
