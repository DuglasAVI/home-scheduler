import { useEffect } from 'react';
import { useQueryClient, type QueryClient, type QueryKey } from '@tanstack/react-query';

// A hint never contains record data. Keep the authenticated snapshots and
// the offline overlays as the only sources for rendering.
export function startFamilySync(client: QueryClient, user: number, family: number) {
  const keys: Record<string, QueryKey> = {
    families: ['families', user], calendars: ['calendars', user, family],
    entries: ['entries', user, family], homes: ['homes', user, family],
    browse: ['browse', family], members: ['members', family],
  };
  const allKeys = Object.keys(keys);
  const dirty = new Set<string>();
  let source: EventSource | undefined;
  let batch: number | undefined, watchdog: number | undefined, reconnect: number | undefined;
  let failures = 0, lastFull = Date.now(), live = false, disposed = false;
  const visible = () => !disposed && !document.hidden && navigator.onLine;

  function schedule() {
    if (batch !== undefined || !visible()) return;
    batch = window.setTimeout(() => {
      batch = undefined;
      if (!visible()) return;
      for (const name of dirty) {
        const queryKey = keys[name];
        // An older read can complete after the commit. Wait for it without
        // cancelling it, then fetch once more for the whole burst.
        if (client.isFetching({ queryKey })) continue;
        dirty.delete(name);
        void client.invalidateQueries({ queryKey }, { cancelRefetch: false });
      }
      if (dirty.size) schedule();
    }, 250);
  }
  function refresh(scope = 'all') {
    const names = scope === 'shopping' ? ['homes']
      : scope === 'entries' ? ['entries', 'browse']
      : scope === 'calendars' ? ['calendars', 'entries', 'browse']
      : allKeys;
    for (const name of names) dirty.add(name);
    if (names === allKeys) lastFull = Date.now();
    schedule();
  }
  function disconnect() {
    source?.close();
    source = undefined;
    live = false;
    window.clearTimeout(watchdog);
    window.clearTimeout(reconnect);
  }
  function verifyMembership() {
    // Access to another family may have changed while we watched the last
    // one. Don't wait for the fallback poll if the new stream never opens.
    dirty.add('families');
    schedule();
  }
  function failed() {
    const wasLive = live;
    disconnect();
    if (!visible()) return;
    // The session or family membership may have been revoked.
    if (wasLive) refresh();
    else if (!failures) verifyMembership();
    const delay = Math.min(60_000, 5000 * 2 ** Math.min(failures++, 4));
    reconnect = window.setTimeout(connect, delay);
  }
  function armTimeout() {
    window.clearTimeout(watchdog);
    // A proxy can accept a stream but buffer all of its messages.
    watchdog = window.setTimeout(() => {
      failed();
      refresh();
    }, 45_000);
  }
  function connect() {
    if (!visible() || source) return;
    if (typeof EventSource === 'undefined') return verifyMembership();
    try {
      const stream = new EventSource('/api/families/' + family + '/events?user=' + user);
      source = stream;
      armTimeout();
      stream.addEventListener('change', event => {
        if (stream !== source || !visible()) return;
        live = true;
        armTimeout();
        refresh((event as MessageEvent<string>).data);
      });
      stream.addEventListener('pulse', () => {
        if (stream !== source) return;
        failures = 0;
        armTimeout();
      });
      stream.onerror = () => { if (stream === source) failed(); };
    } catch { failed(); }
  }
  function visibility() {
    disconnect();
    window.clearTimeout(batch);
    batch = undefined;
    if (visible()) {
      failures = 0;
      refresh();
      connect();
    }
  }
  const poll = window.setInterval(() => {
    if (!visible()) return;
    if (!live || Date.now() - lastFull >= 300_000) refresh();
    else {
      for (const [name, queryKey] of Object.entries(keys)) {
        if (client.getQueryCache().find({ queryKey, exact: false, type: 'active', predicate: q => q.state.status === 'error' })) dirty.add(name);
      }
      if (dirty.size) schedule();
    }
  }, 30_000);
  document.addEventListener('visibilitychange', visibility);
  connect();
  return () => {
    disposed = true;
    document.removeEventListener('visibilitychange', visibility);
    window.clearInterval(poll);
    window.clearTimeout(batch);
    disconnect();
  };
}

export function useFamilySync(user: number, family: number | undefined, offline: boolean) {
  const client = useQueryClient();
  useEffect(() => {
    if (family && !offline) return startFamilySync(client, user, family);
  }, [client, family, offline, user]);
}
