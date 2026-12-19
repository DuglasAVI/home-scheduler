import type { QueryClient } from '@tanstack/react-query';
import { addDays, differenceInCalendarDays, getISODay, parseISO } from 'date-fns';
import { isoDate } from './dates';
import { api, ApiError, jsonOptions } from './api';
import { keys, read } from './snapshots';
import type { Entry, EntryInput, User } from './types';

export type Item = { categoryId: number; id: number; title: string; author: string; planned: boolean; version: number };
export type Home = { id: number; name: string; main: boolean; archived: boolean; items: Item[] };
type Purchase = Pick<Item, 'title' | 'planned' | 'categoryId'>;
type Target = { family: number; id: number; version: number; title: string };
export type Change = Target & (
  | { kind: 'entries'; input?: EntryInput & { deletedOccurrences?: string[] }; occurrence?: string; color: string; author: string }
  | { kind: 'homes'; home: number; input?: Purchase }
);
export type Pending = Change & { owner: number; key: string; attempted: boolean; error?: string };

const prefix = (owner: number) => 'scheduler:outbox:' + owner + ':';
const slot = (op: Pending) => prefix(op.owner) + op.key;
function notify() { window.dispatchEvent(new Event('scheduler:queue')); }

export function pending(owner: number) {
  return keys(prefix(owner)).map(key => read<Pending>(key))
    .filter((op): op is Pending => op?.owner === owner);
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
  if (previous.attempted) throw new Error('Дождитесь подтверждения предыдущего изменения или проверьте очередь.');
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
  return { path, method, data: op.input && { ...op.input, version: op.version } };
}

async function send(client: QueryClient, op: Pending, immediate: boolean) {
  const { path, method, data } = requestFor(op);
  if (!op.attempted) store({ ...op, attempted: true }, !immediate);
  try {
    await api(path, {
      ...(data ? jsonOptions(method, data) : { method }),
      headers: { 'X-Scheduler-User': String(op.owner), 'Idempotency-Key': op.key },
    });
  } catch (reason) {
    if (!(reason instanceof ApiError)) throw reason;
    if ([0, 401, 408, 429].includes(reason.status) || reason.status >= 500) {
      notify();
      return false;
    }
    if (immediate) {
      discard(op);
      throw reason;
    }
    store({ ...op, attempted: true, error: reason.message });
    return true;
  }
  await client.invalidateQueries({ queryKey: [op.kind, op.owner, op.family] });
  discard(op);
  return true;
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
    const op = { ...next, id, key, owner, attempted: false };
    if (offline || !navigator.onLine || previous) store(op);
    else await send(client, op, true);
  });
}

export function flush(client: QueryClient, owner: number, active: () => boolean) {
  return locked(owner, async () => {
    for (const op of pending(owner)) {
      if (!active()) break;
      if (!op.error && !await send(client, op, false)) break;
    }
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

export function localHomes(homes: Home[], changes: Pending[], family: number, user: User) {
  return homes.map(home => {
    let items = home.items;
    for (const op of changes) {
      if (op.kind !== 'homes' || op.family !== family || op.home !== home.id || op.error) continue;
      const original = items.find(item => item.id === op.id);
      items = items.filter(item => item.id !== op.id);
      if (op.input) items = [...items, { ...op.input, id: op.id, version: op.version, author: original?.author ?? user.username }];
    }
    return { ...home, items };
  });
}
