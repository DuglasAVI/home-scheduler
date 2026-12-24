import type { User } from './types';
import { api } from './api';

export const sessionKey = 'scheduler:session';
const prefix = 'scheduler:cache:';

export function read<T>(key: string): T | undefined {
  try { return JSON.parse(localStorage.getItem(key) ?? 'null') ?? undefined; }
  catch { return undefined; }
}

export function keys(prefix: string): string[] {
  try { return Object.keys(localStorage).filter(key => key.startsWith(prefix)); }
  catch { return []; }
}

function cache(key: string, data: unknown) {
  try { localStorage.setItem(key, JSON.stringify(data)); }
  catch { window.dispatchEvent(new Event('scheduler:storage-full')); }
}

export function remembered() {
  const saved = read<{ user: User; checked: number }>(sessionKey);
  if (saved && Date.now() - saved.checked < 30 * 86400_000) return saved.user;
}

export function forget() {
  try {
    localStorage.removeItem(sessionKey);
    for (const key of keys(prefix)) localStorage.removeItem(key);
  } catch { /* Storage disabled. */ }
}

export function remember(user: User) {
  if (remembered()?.id !== user.id) forget();
  cache(sessionKey, { user, checked: Date.now() });
}

// Cache only explicitly selected read models. Credentials, invite codes,
// settings, search results and other API responses never enter storage.
export function snapshot<T>(key: readonly unknown[], url: string) {
  const [, user, family] = key;
  const name = prefix + user + ':' + (family ?? '') + ':' + key[0] + ':' + key.slice(3).join(':');
  return {
    queryKey: key,
    initialData: () => read<T>(name),
    initialDataUpdatedAt: 0,
    // The family stream handles visibility and the session handles reconnects.
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    retry: false,
    queryFn: async ({ signal }: { signal: AbortSignal }) => {
      const result = await api<T>(url, { signal, headers: { 'X-Scheduler-User': String(user) } });
      if (!signal.aborted && remembered()?.id === user) {
        if (key[0] === 'entries') {
          const ranges = keys(prefix + user + ':' + family + ':entries:');
          if (ranges.length >= 8 && !ranges.includes(name)) localStorage.removeItem(ranges[0]);
        }
        cache(name, result);
      }
      return result;
    },
  };
}
