import { useEffect } from 'react';
import { useQueryClient } from '@tanstack/react-query';

// Hints only. The existing authenticated query merges the snapshot with the
// local outbox and also polls when EventSource or the proxy is unavailable.
export function useShoppingEvents(user: number, family: number, offline: boolean) {
  const client = useQueryClient();
  useEffect(() => {
    if (offline || typeof EventSource === 'undefined') return;
    let source: EventSource | undefined;
    let timer: number | undefined;
    const queryKey = ['homes', user, family];
    const refresh = () => {
      if (timer !== undefined) return;
      timer = window.setTimeout(() => {
        timer = undefined;
        if (document.hidden) return;
        // A snapshot started before this event may still be in flight.
        if (client.isFetching({ queryKey })) return refresh();
        void client.invalidateQueries({ queryKey });
      }, 350);
    };
    const connect = () => {
      source?.close();
      if (document.hidden) return;
      source = new EventSource('/api/families/' + family + '/homes/events?user=' + user);
      source.onopen = refresh;
      source.addEventListener('shopping', refresh);
    };
    connect();
    document.addEventListener('visibilitychange', connect);
    return () => {
      document.removeEventListener('visibilitychange', connect);
      source?.close();
      window.clearTimeout(timer);
    };
  }, [client, family, offline, user]);
}
