import { describe, expect, it } from 'vitest';
import { compose, localEntries, localHomes, rebasePurchase, requestFor, type Pending } from './outbox';

const user = { id: 8, username: 'test' };
const range = { from: '2026-12-01', to: '2026-12-31' };
const common = { owner: user.id, family: 7, id: -10, key: 'local', attempted: false, title: 'Хлеб', version: 1 };
const item: Pending = { ...common, kind: 'homes', home: 3, input: { title: 'Хлеб', categoryId: 0, planned: false } };
const event: Pending = { ...common, kind: 'entries', color: '#ffffff', author: 'test', input: {
  title: 'Занятие', notes: '', calendarId: 0, entryDate: '2026-12-14', endDate: '2026-12-14', version: 1,
  remindMinutes: null, startTime: '15:00', repeat: 'weekly', weekdays: [1, 3], until: '2026-12-21',
} };

describe('offline edits', () => {
  it('hides a confirmed temporary row once a fresh snapshot contains the server row', () => {
    const saved = { id: 11, title: 'Хлеб', categoryId: 0, planned: false, author: 'test', version: 1 };
    const home = { id: 3, name: 'Дом', main: true, archived: false, items: [saved] };
    const changes = [{ ...item, attempted: true, confirmedAt: 123 }];
    expect(localHomes([home], changes, 7, user, 124)[0].items).toEqual([saved]);
    expect(localHomes([{ ...home, items: [] }], changes, 7, user, 122)[0].items[0].id).toBe(item.id);
  });
  it('keeps offline purchases, buyer and original timestamp until confirmation or undo', () => {
    const boughtAt = '2026-03-01T10:15:00.000Z';
    const done = { ...item, input: { ...item.input!, boughtAt } };
    const saved: Pending = { ...common, ...compose(done, item)! };
    const homes = [{ id: 3, main: true, name: 'Дом', archived: false, items: [] }];
    const preview = localHomes(homes, [saved], 7, user)[0];
    expect(preview.items).toHaveLength(0);
    expect(preview.bought?.[0]).toMatchObject({ title: 'Хлеб', buyer: user.username, boughtAt });
    expect(requestFor(saved)).toMatchObject({ method: 'POST', data: { boughtAt } });
    const undo: Pending = { ...common, ...compose(item, saved)! };
    expect(localHomes([preview], [undo], 7, user)[0].items).toHaveLength(1);
    expect(localHomes([preview], [undo], 7, user)[0].bought).toBeUndefined();
    expect(requestFor({ ...undo, id: 10, version: 3 })).toMatchObject({ method: 'PUT', data: { version: 3 } });
  });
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
  it('keeps new offline series and queues removed dates with the original POST', () => {
    const remove = { ...event, input: undefined, occurrence: '2026-12-16' };
    const saved = JSON.parse(JSON.stringify(compose(remove, event))) as Pending;
    if (saved.kind !== 'entries') throw new Error('Expected calendar operation');
    // A tab opened before the upgrade must send the same body and idempotency fingerprint.
    const legacyBody = { ...saved.input, version: saved.version, occurrence: saved.occurrence };
    expect(legacyBody.deletedOccurrences).toEqual(['2026-12-16']);
    expect(JSON.stringify(legacyBody)).toBe(JSON.stringify(requestFor(saved).data));
    expect(localEntries([], [saved], 7, user, range).map(e => e.entryDate)).toEqual(['2026-12-14', '2026-12-21']);
    const rename = { ...event, input: { ...event.input!, title: 'Новое' } };
    const edited = { ...common, ...compose(rename, saved)! };
    const next = compose({ ...remove, occurrence: '2026-12-14' }, edited)!;
    expect(requestFor({ ...common, ...next })).toMatchObject({
      method: 'POST', path: '/api/families/7/entries',
      data: { title: 'Новое', repeat: 'weekly', deletedOccurrences: ['2026-12-16', '2026-12-14'] },
    });
    expect(compose({ ...remove, occurrence: undefined }, saved)).toBeUndefined();
    expect(() => compose({ ...rename, input: { ...rename.input, repeat: 'none' } }, saved)).toThrow();
    expect(() => compose({ ...rename, input: { ...rename.input, endDate: '2026-12-15' } }, saved)).toThrow();
  });
  it('deleting the whole saved series supersedes a queued deletion of one date', () => {
    const all = { ...event, id: 12, version: 3, input: undefined };
    const one = { ...all, occurrence: '2026-12-16' };
    const queued = { ...common, ...compose(all, one)! };
    expect(requestFor(queued)).toMatchObject({ method: 'DELETE', path: '/api/families/7/entries/12?version=3&occurrence=' });
    expect(localEntries(localEntries([], [{ ...event, id: 12 }], 7, user, range), [queued], 7, user, range)).toEqual([]);
    expect(() => compose(all, { ...one, attempted: true })).toThrow();
  });
  it('keeps a moved occurrence distinct from the rest of the series', () => {
    const moved = { ...event, id: 12, occurrence: '2026-12-16', input: { ...event.input!, repeat: 'none', entryDate: '2026-12-17', endDate: '2026-12-17' } };
    const [preview] = localEntries([], [moved], 7, user, range);
    expect(preview.pendingOccurrence).toBe('2026-12-16');
    const remove = compose({ ...moved, input: undefined, occurrence: preview.pendingOccurrence }, moved)!;
    expect(requestFor({ ...common, ...remove }).path).toContain('occurrence=2026-12-16');
    expect(() => compose({ ...event, id: 12 }, moved)).toThrow();
    expect(() => compose({ ...moved, input: { ...moved.input, repeat: 'daily' } }, moved)).toThrow();
    expect(compose({ ...moved, input: { ...moved.input, title: 'Новое' } }, moved)).toMatchObject({
      occurrence: '2026-12-16', input: { title: 'Новое', repeat: 'none' },
    });
  });
});

describe('concurrent shopping changes', () => {
  const base = { id: 8, version: 1, title: 'Хлеб', categoryId: 0, planned: false, author: 'A' };
  const change = { ...common, kind: 'homes' as const, home: 3, id: 8, base, current: { ...base, title: 'Батон', version: 2 } };
  const boughtAt = '2026-12-19T13:00:00Z';
  it('keeps the family rename while marking a purchase', () => {
    expect(rebasePurchase({ ...change, input: { ...base, boughtAt } })).toEqual({
      title: 'Батон', planned: false, categoryId: 0, boughtAt,
    });
  });
  it('cannot overwrite another buyer or silently undo their purchase', () => {
    const current = { ...base, version: 2, boughtAt, buyer: 'B' };
    expect(rebasePurchase({ ...change, current, input: { ...base, boughtAt } })).toBeUndefined();
    expect(rebasePurchase({ ...change, current, input: { ...base, title: 'Другой' } })).toBeUndefined();
  });
  it('cannot undo a later purchase after an offline restore', () => {
    const original = { ...base, boughtAt, buyer: 'A' };
    const restore = { ...change, base: original, input: base };
    expect(rebasePurchase({ ...restore, current: { ...original, version: 3, buyer: 'B' } })).toBeUndefined();
    expect(rebasePurchase({ ...restore, current: { ...original, version: 3, boughtAt: '2026-12-19T13:05:00Z' } })).toBeUndefined();
    expect(rebasePurchase({ ...restore, current: { ...original, version: 2, title: 'Хлебцы' } }))
      .toMatchObject({ title: 'Хлебцы', boughtAt: undefined });
  });
  it('keeps the latest destination on retry of a local edit', () => {
    expect(rebasePurchase({ ...change, current: { ...base, categoryId: 7 }, input: { ...base, title: 'Ржаной' } }))
      .toMatchObject({ title: 'Ржаной', categoryId: 7 });
  });
});
