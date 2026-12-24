import type { QueryClient } from '@tanstack/react-query';
import { addDays, differenceInCalendarDays, getISODay, parseISO } from 'date-fns';
import { isoDate } from './dates';
import { api, ApiError, jsonOptions } from './api';
import { keys, read } from './snapshots';
import type { Entry, EntryInput, User } from './types';

export type Item = { categoryId: number; id: number; title: string; author: string; planned: boolean; version: number; boughtAt?: string; buyer?: string };
export type Home = { id: number; name: string; main: boolean; archived: boolean; items: Item[]; bought?: Item[] };
type Purchase = Pick<Item, 'title' | 'planned' | 'categoryId' | 'boughtAt'>;
type Target = { family: number; id: number; version: number; title: string };
export type Change = Target & (
  | { kind: 'entries'; input?: EntryInput & { deletedOccurrences?: string[] }; occurrence?: string; color: string; author: string }
  | { kind: 'homes'; home: number; input?: Purchase; shoppingV2?: boolean; base?: Item; current?: Item; timezone?: string; retryKey?: string }
);
export type Pending = Change & { owner: number; key: string; attempted: boolean; confirmedAt?: number; error?: string; order?: number;
  failure?: { status: number; at: number; attempts: number };
  removal?: { deadline: number; previous?: Pending } };

const prefix = (owner: number) => 'scheduler:outbox:' + owner + ':';
// Old tabs interpret any input as an active item. Keep the shared lock and
// drain legacy requests, but never expose new shopping changes to those tabs.
const shoppingPrefix = (owner: number) => 'scheduler:shopping-v2:' + owner + ':';
// A legacy tab would interpret DELETE as a purchase. Keep removals separate.
const removalPrefix = (owner: number) => 'scheduler:discard:' + owner + ':';
const slot = (op: Pending) => (op.removal ? removalPrefix : op.kind === 'homes' && op.shoppingV2 ? shoppingPrefix : prefix)(op.owner) + op.key;
export function isQueueKey(key: string, owner: number) {
  return key.startsWith(removalPrefix(owner)) || key.startsWith(prefix(owner)) || key.startsWith(shoppingPrefix(owner));
}
function notify() { window.dispatchEvent(new Event('scheduler:queue')); }

export function pending(owner: number) {
  return [...keys(removalPrefix(owner)), ...keys(shoppingPrefix(owner)), ...keys(prefix(owner))].map(key => read<Pending>(key))
    .filter((op): op is Pending => op?.owner === owner)
    .sort((a, b) => (a.order ?? 0) - (b.order ?? 0));
}

function store(op: Pending, visible = true) {
  try { localStorage.setItem(slot(op), JSON.stringify(op)); }
  catch { throw new Error('Не удалось сохранить изменение на устройстве. Проверьте свободное место и доступ к хранилищу.'); }
  if (visible) notify();
}

export function discard(op: Pending) {
  localStorage.removeItem(slot(op));
  notify();
}

export function compose(change: Change, previous?: Pending): Change | undefined {
  if (change.kind === 'entries' && change.occurrence && change.input?.repeat && change.input.repeat !== 'none')
    throw new Error('Сначала синхронизируйте отдельный повтор, чтобы создать из него серию.');
  if (!previous) {
    if (change.id < 0 && !change.input) return;
    if (change.id < 0) throw new Error('Обновите список перед изменением.');
    return change;
  }
  if (previous.removal || previous.attempted) throw new Error('Дождитесь подтверждения предыдущего изменения или проверьте очередь.');
  if (previous.kind === 'entries' && change.kind === 'entries') {
    if (change.id < 0 && change.occurrence && !change.input && previous.input) {
      // Older open tabs also forward all fields of input when flushing the shared queue.
      const deleted = new Set(previous.input.deletedOccurrences);
      deleted.add(change.occurrence);
      if (deleted.size > 64) throw new Error('Синхронизируйте серию перед удалением других повторов.');
      return { ...previous, input: { ...previous.input, deletedOccurrences: [...deleted] } };
    }
    if (!change.input && !change.occurrence) return change.id < 0 ? undefined : change;
    if (previous.occurrence !== change.occurrence)
      throw new Error('Сначала синхронизируйте предыдущую правку этой серии.');
    if (previous.input?.deletedOccurrences?.length && change.input) {
      const before = previous.input, after = change.input;
      if (before.entryDate !== after.entryDate || before.endDate !== after.endDate || before.repeat !== after.repeat ||
          (before.until ?? '') !== (after.until ?? '') || String(before.weekdays) !== String(after.weekdays))
        throw new Error('Синхронизируйте удалённые повторы перед изменением расписания серии.');
      return { ...change, input: { ...after, deletedOccurrences: before.deletedOccurrences } };
    }
  }
  if (change.id < 0 && !change.input) return;
  return change;
}

export function requestFor(op: Pending) {
  const base = '/api/families/' + op.family;
  const method = !op.input ? 'DELETE' : op.id < 0 ? 'POST' : 'PUT';
  const suffix = op.id < 0 ? '' : '/' + op.id;
  if (op.kind === 'entries') {
    const query = op.input ? '' : '?version=' + op.version + '&occurrence=' + (op.occurrence ?? '');
    const data = op.input && { ...op.input, version: op.version, occurrence: op.occurrence };
    return { path: base + '/entries' + suffix + query, method, data };
  }
  const path = base + '/homes/' + op.home + '/items' + suffix + (op.input ? '' : '/' + op.version);
  if (op.removal) return { path: path + '/discard', method: 'DELETE', data: undefined };
  return { path, method, data: op.input && { ...op.input, version: op.version } };
}

async function send(op: Pending, immediate: boolean) {
  // A prior write succeeded, but the following GET may have hit a rate limit.
  // Retrying only the read leaves the next request budget for unsent rows.
  if (op.confirmedAt) return 'sent';
  const { path, method, data } = requestFor(op);
  if (!op.attempted) store({ ...op, attempted: true }, !immediate);
  try {
    await api(path, {
      ...(data ? jsonOptions(method, data) : { method }),
      headers: { 'X-Scheduler-User': String(op.owner), 'Idempotency-Key': op.kind === 'homes' ? op.retryKey ?? op.key : op.key },
    });
  } catch (reason) {
    if (!(reason instanceof ApiError)) throw reason;
    // Keep diagnostics on this device only. Never persist request headers,
    // a response body or an exception trace with a retry.
    const failure = { status: reason.status, at: Date.now(), attempts: (op.failure?.attempts ?? 0) + 1 };
    const failed = { ...op, attempted: true, failure };
    if ([0, 401, 408, 429].includes(reason.status) || reason.status >= 500) {
      // The attempted operation and its idempotency key are already durable.
      // A full store must not make a queued create look like a failed save.
      try {
        if (localStorage.getItem(slot(op))) store(failed, false);
      } catch {
        window.dispatchEvent(new Event('scheduler:storage-full'));
      }
      notify();
      return 'retry';
    }
    if (reason.status === 409 && failed.kind === 'homes' && failed.input && reason.current?.id === failed.id) {
      store({ ...failed, error: reason.message, current: reason.current });
      return 'conflict';
    }
    if (immediate) {
      discard(op);
      throw reason;
    }
    store({ ...failed, error: reason.message });
    return 'conflict';
  }
  if (localStorage.getItem(slot(op))) store({ ...op, attempted: true, failure: undefined, confirmedAt: Date.now() }, false);
  return 'sent';
}

async function refresh(client: QueryClient, sent: Pending[]) {
  const groups = new Map(sent.map(op => [op.kind + ':' + op.family, op]));
  for (const { kind, owner, family } of groups.values()) {
    try {
      await client.invalidateQueries({ queryKey: [kind, owner, family] }, { throwOnError: true });
    } catch {
      // Keep local previews until the next successful read.
      notify();
      continue;
    }
    for (const op of sent) {
      if (op.kind === kind && op.family === family) localStorage.removeItem(slot(op));
    }
    notify();
  }
}

// Serialize edits and retries across tabs. The database also deduplicates
// replay after a crash or when the response was lost.
function locked<T>(owner: number, work: () => Promise<T>) {
  return navigator.locks ? navigator.locks.request(prefix(owner), work) : work();
}

export function commit(client: QueryClient, owner: number, change: Change, offline: boolean) {
  return locked(owner, async () => {
    const previous = pending(owner).find(op => op.kind === change.kind && op.family === change.family && op.id === change.id);
    const next = compose(change, previous);
    if (!next) {
      if (previous) discard(previous);
      return;
    }
    const key = previous?.key ?? crypto.randomUUID();
    const id = change.id || -(parseInt(key.slice(0, 12).replace('-', ''), 16) + 1);
    const op = { ...next, id, key, owner, attempted: false, order: previous?.order ?? Date.now(),
      shoppingV2: next.kind === 'homes' };
    if (previous?.kind === 'homes' && op.kind === 'homes') op.base = previous.base ?? op.base;
    if (offline || !navigator.onLine || previous) {
      store(op, false);
      if (previous && slot(previous) !== slot(op)) localStorage.removeItem(slot(previous));
      notify();
    } else {
      const result = await send(op, true);
      if (result === 'sent') await refresh(client, [op]);
      if (result === 'conflict') await client.invalidateQueries({ queryKey: [op.kind, owner, op.family] });
    }
  });
}

// Delay dispatch, not just the UI. Undo needs no network and never recreates
// an item that somebody else has bought, changed or removed in the meantime.
export function removePurchase(owner: number, family: number, home: number, item: Item) {
  return locked(owner, async () => {
    const previous = pending(owner).find(op => op.kind === 'homes' && op.family === family && op.id === item.id);
    if (item.boughtAt || (item.id < 0 && !previous) || (previous && (previous.kind !== 'homes' ||
        previous.home !== home || previous.attempted || previous.removal || !previous.input || previous.input.boughtAt ||
        previous.base?.boughtAt || previous.version !== item.version)))
      throw new Error('Сначала синхронизируйте изменения этой покупки.');
    const now = Date.now();
    store({ kind: 'homes', owner, family, home, id: item.id, version: item.version, title: item.title,
      attempted: false, key: crypto.randomUUID(), order: now, removal: { deadline: now + 10_000, previous } }, false);
    if (previous) localStorage.removeItem(slot(previous));
    notify();
  });
}

export function undoRemoval(op: Pending) {
  const clicked = Date.now();
  return locked(op.owner, async () => {
    const saved = read<Pending>(slot(op));
    if (!saved?.removal || saved.attempted || saved.removal.deadline <= clicked) return;
    if (saved.removal.previous) store(saved.removal.previous, false);
    discard(saved);
  });
}

// Persist the complete list before starting any requests. Each title has
// its own stable key so a pending row remains editable without a connection.
export function queuePurchases(owner: number, family: number, home: number, inputs: Purchase[]) {
  return locked(owner, async () => {
    const saved: Pending[] = [];
    const order = Date.now();
    try {
      for (const input of inputs) {
        const key = crypto.randomUUID();
        const id = -(parseInt(key.slice(0, 12).replace('-', ''), 16) + 1);
        const op: Pending = { kind: 'homes', shoppingV2: true, family, home, id, version: 1, title: input.title,
          input, owner, key, attempted: false, order: order + saved.length };
        store(op, false);
        saved.push(op);
      }
    } catch (error) {
      for (const op of saved) localStorage.removeItem(slot(op));
      throw error;
    } finally { notify(); }
  });
}

export function flush(client: QueryClient, owner: number, active: () => boolean) {
  // Both the lock and earlier requests can delay this flush beyond the
  // deadline while a timely undo waits behind it in the same queue.
  const started = Date.now();
  return locked(owner, async () => {
    const sent: Pending[] = [];
    for (const op of pending(owner)) {
      if (!active() || !navigator.onLine) break;
      if (op.error) continue;
      if (op.removal) {
        if (op.removal.deadline > started) continue;
        // An offline addition has no server counterpart.
        if (op.id < 0) { discard(op); continue; }
      }
      const result = await send(op, false);
      if (result === 'retry') break;
      if (result === 'sent') sent.push(op);
      if (result === 'conflict' && op.kind === 'homes')
        await client.invalidateQueries({ queryKey: [op.kind, owner, op.family] });
    }
    if (active()) await refresh(client, sent);
  });
}

type Range = { from: string; to: string };

// Keep server-side exceptions when only the text or color of a series changes.
function preview(entry: Entry, originals: Entry[], range: Range) {
  if (!entry.repeat || entry.repeat === 'none') return [entry];
  const old = originals[0];
  if (old && old.seriesStart === entry.entryDate && old.seriesEnd === entry.endDate &&
      old.repeat === entry.repeat && (old.until ?? '') === (entry.until ?? '') &&
      String(old.weekdays) === String(entry.weekdays)) {
    return originals.map(e => ({ ...e, ...entry, entryDate: e.entryDate, endDate: e.endDate }));
  }
  const start = parseISO(entry.entryDate);
  const span = differenceInCalendarDays(parseISO(entry.endDate), start);
  if (!Number.isFinite(span) || span < 0 || span > 366) return [entry];
  const first = addDays(parseISO(range.from), -span);
  const last = parseISO(range.to);
  const result: Entry[] = [];
  for (let d = first < start ? start : first; d <= last; d = addDays(d, 1)) {
    const date = isoDate(d);
    if (entry.until && date > entry.until) break;
    if (entry.repeat === 'weekdays' && getISODay(d) > 5) continue;
    if (entry.repeat === 'weekly' && !entry.weekdays?.includes(getISODay(d))) continue;
    if (entry.repeat === 'monthly' && d.getDate() !== start.getDate()) continue;
    if (entry.repeat === 'yearly' && date.slice(5) !== entry.entryDate.slice(5)) continue;
    result.push({ ...entry, seriesStart: entry.entryDate, seriesEnd: entry.endDate,
      entryDate: date, endDate: isoDate(addDays(d, span)) });
  }
  return result;
}

export function localEntries(entries: Entry[], changes: Pending[], family: number, user: User, range: Range) {
  let result = entries;
  for (const op of changes) {
    if (op.kind !== 'entries' || op.family !== family || op.error) continue;
    result = result.filter(e => e.id !== op.id || (op.occurrence && e.entryDate !== op.occurrence));
    if (op.input) {
      const { deletedOccurrences, ...input } = op.input;
      const visible = preview({
        ...input, id: op.id, familyId: family, color: op.color, createdBy: op.author,
        updatedBy: user.username, updatedAt: '', version: op.version, pendingOccurrence: op.occurrence,
      }, entries.filter(e => e.id === op.id), range);
      result = [...result, ...visible.filter(e => !deletedOccurrences?.includes(e.entryDate))];
    }
  }
  return result;
}

export function localHomes(homes: Home[], changes: Pending[], family: number, user: User, updatedAt = 0) {
  return homes.map(home => {
    let items = [...home.items, ...(home.bought ?? [])];
    for (const op of changes) {
      if (op.kind !== 'homes' || op.family !== family || op.home !== home.id || op.error) continue;
      if (op.confirmedAt && op.confirmedAt < updatedAt) continue;
      const original = items.find(item => item.id === op.id);
      if (op.removal && original && (original.version !== op.version || original.boughtAt)) continue;
      items = items.filter(item => item.id !== op.id);
      if (op.input) items.push({ ...op.input, id: op.id, version: op.version,
        author: original?.author ?? user.username, buyer: op.input.boughtAt ? user.username : undefined });
    }
    const cutoff = Date.now() - 90 * 86_400_000;
    const bought = items.filter(i => i.boughtAt && Date.parse(i.boughtAt) > cutoff)
      .sort((a,b) => Date.parse(b.boughtAt!) - Date.parse(a.boughtAt!) || b.id - a.id);
    return { ...home, items: items.filter(i => !i.boughtAt), bought: bought.length ? bought : undefined };
  });
}

// Reapply only fields the local user changed. Never turn somebody else's
// purchase back into an active row as a side effect of a rename or move.
export function rebasePurchase(op: Pending): Purchase | undefined {
  if (op.kind !== 'homes' || !op.input || !op.current || !op.base) return;
  const { current, base, input } = op;
  const toggled = !!base.boughtAt !== !!input.boughtAt;
  if (current.boughtAt && !(toggled && !input.boughtAt &&
    base.boughtAt === current.boughtAt && base.buyer === current.buyer)) return;
  const moved = base.categoryId !== input.categoryId || base.planned !== input.planned;
  const title = base.title !== input.title ? input.title : current.title;
  const { categoryId, planned } = moved ? input : current;
  const boughtAt = toggled ? input.boughtAt : current.boughtAt;
  if (current.title === title && current.categoryId === categoryId &&
      current.planned === planned && !!current.boughtAt === !!boughtAt) return;
  return { title, categoryId, planned, boughtAt };
}

export function resolvePurchase(op: Pending, retry: boolean) {
  return locked(op.owner, async () => {
    const saved = read<Pending>(slot(op));
    if (op.kind !== 'homes' || saved?.kind !== 'homes' || !saved.error || !saved.current ||
        saved.current.version !== op.current?.version || saved.retryKey !== op.retryKey) return;
    if (!retry) return discard(saved);
    const input = rebasePurchase(saved);
    if (!input) return;
    // Replace the same storage slot atomically, but use a fresh HTTP key.
    store({ ...saved, base: saved.current, version: saved.current.version, current: undefined,
      retryKey: crypto.randomUUID(), input, title: input.title, error: undefined, failure: undefined, attempted: false });
  });
}
