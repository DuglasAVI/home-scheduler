import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { CloudOff, RefreshCw } from 'lucide-react';
import { api, jsonOptions } from '../lib/api';
import { purchaseTime } from '../lib/shopping';
import { discard, flush, isQueueKey, pending, undoRemoval, rebasePurchase, resolvePurchase, type Pending } from '../lib/outbox';
import { forget, remember, remembered, sessionKey } from '../lib/snapshots';
import type { User } from '../lib/types';
import { AuthScreen } from './AuthScreen';

const SessionContext = createContext<{
  user: User; offline: boolean; changes: Pending[]; logout: () => void; sync: () => Promise<void>;
} | null>(null);
export const useSession = () => useContext(SessionContext)!;

export function Session({ children }: { children: ReactNode }) {
  const client = useQueryClient();
  const [user, setUser] = useState<User | null>();
  const [offline, setOffline] = useState(!navigator.onLine);
  const [storageError, setStorageError] = useState(false);
  const [changes, setChanges] = useState<Pending[]>([]);
  const current = useRef<User | null | undefined>(undefined);
  const busy = useRef(false);
  const epoch = useRef(0);

  const accept = useCallback((next: User | null, verified = true) => {
    if (verified) {
      if (next) remember(next);
      else forget();
      setOffline(false);
    }
    if (current.current?.id !== next?.id) client.clear();
    current.current = next;
    setUser(next);
    setChanges(next ? pending(next.id) : []);
  }, [client]);

  const sync = useCallback(async () => {
    if (busy.current || current.current === null) return;
    const generation = epoch.current;
    const active = () => generation === epoch.current;
    busy.current = true;
    try {
      const result = await api<{ user: User | null }>('/api/me');
      if (!active()) return;
      if (!result || (result.user !== null && !result.user?.id)) throw new Error('Invalid session response');
      const recovering = offline || current.current === undefined;
      accept(result.user);
      if (result.user) {
        await flush(client, result.user.id, active);
        if (recovering && active()) await client.invalidateQueries({ type: 'active' });
      }
    } catch {
      if (!active()) return;
      setOffline(true);
      const saved = remembered();
      if (current.current === undefined && saved) accept(saved, false);
    } finally {
      busy.current = false;
      if (!active() && current.current !== null) void check.current();
    }
  }, [accept, client, offline]);
  const retrySoon = offline || changes.some(op => !op.error);
  const check = useRef(sync);
  check.current = sync;

  useEffect(() => {
    const timer = window.setInterval(() => {
      if (!document.hidden && navigator.onLine) void check.current();
    }, retrySoon ? 30_000 : 300_000);
    return () => window.clearInterval(timer);
  }, [retrySoon]);

  useEffect(() => {
    const retry = () => { if (!document.hidden) void check.current(); };
    const disconnected = () => setOffline(true);
    const full = () => setStorageError(true);
    const unauthorized = () => {
      epoch.current++;
      accept(null);
    };
    const queue = () => setChanges(current.current ? pending(current.current.id) : []);
    let updateTimer: number | undefined;
    const storage = (event: StorageEvent) => {
      if (event.key === sessionKey && remembered()?.id !== current.current?.id) {
        epoch.current++;
        client.clear();
        current.current = undefined;
        setUser(undefined);
        retry();
      }
      if (event.key && current.current && isQueueKey(event.key, current.current.id)) {
        queue();
        if (!event.newValue) {
          clearTimeout(updateTimer);
          updateTimer = window.setTimeout(() => {
            if (!document.hidden) void client.invalidateQueries({ type: 'active' }, { cancelRefetch: false });
          }, 150);
        }
      }
    };
    window.addEventListener('scheduler:unauthorized', unauthorized);
    window.addEventListener('scheduler:queue', queue);
    window.addEventListener('scheduler:storage-full', full);
    window.addEventListener('scheduler:offline', disconnected);
    window.addEventListener('offline', disconnected);
    window.addEventListener('online', retry);
    window.addEventListener('storage', storage);
    document.addEventListener('visibilitychange', retry);
    const saved = remembered();
    if (!navigator.onLine && saved) accept(saved, false);
    void check.current();
    return () => {
      clearTimeout(updateTimer);
      window.removeEventListener('scheduler:unauthorized', unauthorized);
      window.removeEventListener('scheduler:queue', queue);
      window.removeEventListener('scheduler:storage-full', full);
      window.removeEventListener('scheduler:offline', disconnected);
      window.removeEventListener('offline', disconnected);
      window.removeEventListener('online', retry);
      window.removeEventListener('storage', storage);
      document.removeEventListener('visibilitychange', retry);
    };
  }, [accept, client]);

  if (user === undefined) return <main className="loading-page">{offline
    ? <div>Нет связи с сервером. На этом устройстве ещё нет сохранённых данных. <button className="secondary-button" onClick={sync}>Повторить</button></div>
    : 'Открываем холодильник…'}</main>;
  if (!user) return <AuthScreen onLogin={next => { accept(next); void check.current(); }}/>;

  const logout = async () => {
    if (pending(user.id).length && !window.confirm('На устройстве есть неотправленные изменения. Удалить их и выйти?')) return;
    try {
      await api('/api/logout', { ...jsonOptions('POST', {}), headers: { 'X-Scheduler-User': String(user.id) } });
      epoch.current++;
      pending(user.id).forEach(discard);
      accept(null);
    } catch { if (current.current) window.alert('Не удалось завершить сеанс на сервере. Повторите выход при подключении к сети.'); }
  };

  return <SessionContext.Provider key={user.id} value={{ user, offline, changes, logout, sync }}>
    {(offline || changes.length > 0 || storageError) && <aside className="sync-status" aria-label="Синхронизация">
      <div role="status">
        {offline && <><CloudOff size={18}/> Офлайн</>}
        {changes.length > 0 && <span>На устройстве · {changes.length}</span>}
        {storageError && <span>Не хватает места для офлайн-копии</span>}
        <button className="text-button" onClick={sync}><RefreshCw size={15}/>Синхронизировать</button>
      </div>
      {changes.filter(op => op.failure && !op.error).map(op => <details key={op.key}>
        <summary>Ждёт повторной отправки · {op.title}</summary>
        <SyncDetails op={op}/>
      </details>)}
      {changes.filter(op => op.error).map(op => op.kind === 'homes' && op.current ?
        <PurchaseConflict key={op.key} op={op} sync={sync} offline={offline}/> : <details key={op.key}>
        <summary>Не отправлено · {op.title} · {op.error}</summary>
        <SyncDetails op={op}/>
        <p>Скопируйте нужные данные перед удалением из очереди. При необходимости внесите изменения заново.</p>
        {op.kind === 'entries' && op.input && <p>{op.input.entryDate} {op.input.startTime} {op.input.notes}</p>}
        <button className="text-button" onClick={() => discard(op)}>Убрать из очереди</button>
      </details>)}
    </aside>}
    {children}
    <RemovalNotices changes={changes} sync={sync}/>
  </SessionContext.Provider>;
}

// Keep deadlines alive across page navigation and restore them after a reload.
function RemovalNotices({ changes, sync }: { changes: Pending[]; sync: () => Promise<void> }) {
  const [now, setNow] = useState(Date.now);
  const [error, setError] = useState('');
  const waiting = changes.filter(op => op.removal && !op.attempted && op.removal.deadline > now);
  const next = waiting[0]?.removal?.deadline;
  useEffect(() => {
    if (!next) return;
    const timer = window.setTimeout(() => {
      setNow(Date.now());
      if (navigator.onLine) void sync();
    }, Math.max(0, next - Date.now()) + 1);
    return () => window.clearTimeout(timer);
  }, [next, sync]);
  if (!waiting.length) return null;
  return <div className="removal-notices" role="status">
    {waiting.map(op => <div key={op.key} className="shop-undo">
      <span title={op.title}>Позиция удалена · {op.title}</span>
      <button onClick={async () => {
        try {
          await undoRemoval(op);
          setError('');
          if (op.removal?.previous && navigator.onLine) void sync();
        } catch (reason) { setError((reason as Error).message); }
      }}>Отменить</button>
    </div>)}
    {error && <p className="form-error">{error}</p>}
  </div>;
}

function SyncDetails({ op }: { op: Pending }) {
  const { failure } = op;
  if (!failure) return null; // Queued by an earlier PWA.
  const action = op.kind === 'entries' ? !op.input ? 'Удаление карточки' : op.id < 0 ? 'Создание карточки' : 'Изменение карточки'
    : op.removal ? 'Удаление покупки' : !op.input || op.input.boughtAt ? 'Отметка о покупке'
    : op.base?.boughtAt ? 'Возврат покупки' : op.id < 0 ? 'Добавление покупки' : 'Изменение покупки';
  const status = failure.status;
  const message = status === 409 ? 'Конфликт версий. Изменение не применено.'
    : status === 404 ? 'Запись или список больше недоступны.'
    : status === 429 ? 'Слишком много запросов. Приложение повторит отправку автоматически.'
    : !op.error ? 'Нет подтверждения от сервера. Приложение повторит отправку автоматически.'
    : 'Сервер отклонил изменение.';
  const current = op.kind === 'homes' && op.current;
  return <div className="sync-details">
    <strong>{message}</strong>
    <div>{action}{op.id > 0 && ' · версия ' + op.version}{current && ' → ' + current.version}</div>
    <small>{new Date(failure.at).toLocaleString('ru-RU')} · {status ? 'HTTP ' + status : 'Нет связи'} · Неудачных попыток {failure.attempts}</small>
  </div>;
}

function PurchaseConflict({ op, sync, offline }: { op: Pending; sync: () => Promise<void>; offline: boolean }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  if (op.kind !== 'homes' || !op.current || !op.input) return null;
  const { current, input } = op;
  const next = rebasePurchase(op);
  const apply = async (retry: boolean) => {
    setBusy(true);
    try {
      await resolvePurchase(op, retry);
      if (retry && !offline) await sync();
    } catch (reason) { setError((reason as Error).message); }
    finally { setBusy(false); }
  };
  return <section className="purchase-conflict" role="status">
    <strong>{current.title} · {current.boughtAt
      ? 'Уже куплено · ' + current.buyer + ' · ' + purchaseTime(current.boughtAt, op.timezone ?? Intl.DateTimeFormat().resolvedOptions().timeZone)
      : 'Список изменился'}</strong>
    {next ? <p>{input.boughtAt ? 'Вы отметили покупку до обновления списка.'
      : input.title !== op.base?.title ? 'Ваше название — ' + input.title : 'Вы изменили список для этой покупки.'}</p>
      : input.title !== current.title && <p>Ваш вариант — {input.title}</p>}
    {op.failure && <details><summary>Подробности конфликта</summary><SyncDetails op={op}/></details>}
    <button className="text-button" disabled={busy} onClick={() => void apply(false)}>
      {next ? 'Оставить как есть' : 'Понятно'}
    </button>
    {next && <button className="text-button" disabled={busy} onClick={() => void apply(true)}>
      {next.boughtAt ? 'Отметить купленным' : 'Применить мою правку'}
    </button>}
    {error && <p role="alert">{error}</p>}
  </section>;
}
