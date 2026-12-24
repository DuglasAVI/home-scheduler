import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QueryClient } from '@tanstack/react-query';
import { commit, flush, localHomes, pending, queuePurchases, removePurchase, requestFor, undoRemoval } from './outbox';

const user = { id: 8, username: 'test' };
const item = { id: 11, version: 3, title: 'Хлеб', categoryId: 0, planned: false, author: 'test' };
const home = { id: 3, name: 'Дом', main: true, archived: false, items: [item] };
const preview = () => localHomes([home], pending(user.id), 7, user)[0];
const send = () => flush(new QueryClient(), user.id, () => true);

describe('shopping outbox', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    const data: Record<string, string> = Object.create(null);
    vi.stubGlobal('localStorage', Object.assign(data, {
      setItem(key: string, value: string) { data[key] = value; },
      removeItem(key: string) { delete data[key]; },
      getItem(key: string) { return data[key] ?? null; },
    }));
    vi.stubGlobal('window', { dispatchEvent: vi.fn(), setTimeout, clearTimeout });
    vi.stubGlobal('navigator', { onLine: true });
    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })));
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('keeps the original create and retry key if diagnostics exceed the storage quota', async () => {
    const save = localStorage.setItem.bind(localStorage);
    localStorage.setItem = (key, value) => {
      if (JSON.parse(value).failure) throw new DOMException('Full', 'QuotaExceededError');
      save(key, value);
    };
    vi.mocked(fetch).mockResolvedValueOnce(new Response(null, { status: 429 }));
    await commit(new QueryClient(), 8, {
      kind: 'homes', family: 7, home: 3, id: 0, version: 1, title: 'Хлеб',
      input: { title: 'Хлеб', categoryId: 0, planned: false },
    }, false);
    expect(pending(8)).toHaveLength(1);
    expect(window.dispatchEvent).toHaveBeenCalledWith(expect.objectContaining({ type: 'scheduler:storage-full' }));
    expect(window.dispatchEvent).toHaveBeenCalledWith(expect.objectContaining({ type: 'scheduler:queue' }));
    const key = pending(8)[0].key;
    await send();
    expect(vi.mocked(fetch).mock.calls.map(([, opts]) => new Headers(opts?.headers).get('Idempotency-Key'))).toEqual([key, key]);
    expect(pending(8)).toHaveLength(0);
  });

  it('hides an item immediately and allows undo until the deadline even during sync', async () => {
    await removePurchase(8, 7, 3, item);
    expect(preview().items).toHaveLength(0);
    expect(preview().bought).toBeUndefined();
    vi.advanceTimersByTime(9999);
    await send();
    expect(fetch).not.toHaveBeenCalled();
    await undoRemoval(pending(8)[0]);
    expect(preview().items).toEqual([item]);
    expect(pending(8)).toHaveLength(0);
  });

  it('sends one versioned discard and keeps concurrent purchases visible', async () => {
    await removePurchase(8, 7, 3, item);
    const op = pending(8)[0];
    const bought = [{ ...item, version: 4, buyer: 'B', boughtAt: new Date().toISOString() }];
    expect(localHomes([{ ...home, items: [], bought }], [op], 7, user)[0].bought).toEqual(bought);
    expect(requestFor(op).path).toBe('/api/families/7/homes/3/items/11/3/discard');
    vi.advanceTimersByTime(10_000);
    await undoRemoval(op);
    await send();
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(fetch).toHaveBeenCalledWith(requestFor(op).path, expect.objectContaining({ method: 'DELETE' }));
    expect(pending(8)).toHaveLength(0);
  });

  it('restores a queued creation on undo and drops it locally after timeout', async () => {
    await queuePurchases(8, 7, 3, [{ title: 'Лук', categoryId: 0, planned: false }]);
    const original = pending(8)[0];
    const added = preview().items.find(i => i.id < 0)!;
    await removePurchase(8, 7, 3, added);
    await undoRemoval(pending(8)[0]);
    expect(pending(8)).toEqual([original]);
    await removePurchase(8, 7, 3, added);
    vi.advanceTimersByTime(10_000);
    await send();
    expect(fetch).not.toHaveBeenCalled();
    expect(pending(8)).toHaveLength(0);
  });

  it('limits even cached history to the last 90 days', () => {
    const cutoff = Date.now() - 90 * 86_400_000;
    const bought = [cutoff - 1, cutoff, cutoff + 1].map((time, id) => ({ ...item, id, boughtAt: new Date(time).toISOString() }));
    expect(localHomes([{ ...home, bought }], [], 7, user)[0].bought).toEqual([bought[2]]);
  });

  it('honors undo queued behind an earlier flush waiting for the same Web Lock', async () => {
    await removePurchase(8, 7, 3, item);
    let release!: () => void;
    let queue = new Promise<void>(resolve => { release = resolve; });
    vi.stubGlobal('navigator', { onLine: true, locks: {
      request: (_key: string, work: () => Promise<void>) => (queue = queue.then(work)),
    } });
    vi.advanceTimersByTime(7000);
    const flushing = send();
    vi.advanceTimersByTime(2000);
    const undoing = undoRemoval(pending(8)[0]);
    vi.advanceTimersByTime(2000);
    release();
    await Promise.all([flushing, undoing]);
    expect(fetch).not.toHaveBeenCalled();
    expect(preview().items).toEqual([item]);
    expect(pending(8)).toHaveLength(0);
  });

  it('keeps independent deadlines if an earlier request is slow', async () => {
    await removePurchase(8, 7, 3, item);
    vi.advanceTimersByTime(5000);
    await removePurchase(8, 7, 3, { ...item, id: 12, title: 'Сок' });
    vi.advanceTimersByTime(5000);
    vi.mocked(fetch).mockImplementationOnce(async () => {
      vi.advanceTimersByTime(6000);
      return new Response(null, { status: 204 });
    });
    await send();
    expect(pending(8).map(op => op.id)).toEqual([12]);
    await send();
    expect(pending(8)).toHaveLength(0);
  });
});
