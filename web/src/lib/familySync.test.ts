import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QueryClient } from '@tanstack/react-query';
import { startFamilySync } from './familySync';

class Stream extends EventTarget {
  static opened: Stream[] = [];
  closed = false;
  onerror?: () => void;
  constructor(readonly url: string) {
    super();
    Stream.opened.push(this);
  }
  close() { this.closed = true; }
  hint(data: string) { this.dispatchEvent(new MessageEvent('change', { data })); }
  pulse() { this.dispatchEvent(new Event('pulse')); }
}

describe('family sync', () => {
  let page: EventTarget & { hidden: boolean };
  let stop: () => void;
  const tick = (ms: number) => vi.advanceTimersByTime(ms);
  const visibility = (hidden: boolean) => {
    page.hidden = hidden;
    page.dispatchEvent(new Event('visibilitychange'));
  };
  function start() {
    const client = new QueryClient();
    const refresh = vi.spyOn(client, 'invalidateQueries');
    stop = startFamilySync(client, 2, 9);
    return { client, refresh, stream: Stream.opened[0] };
  }
  beforeEach(() => {
    vi.useFakeTimers();
    page = Object.assign(new EventTarget(), { hidden: false });
    Stream.opened = [];
    vi.stubGlobal('document', page);
    vi.stubGlobal('navigator', { onLine: true });
    vi.stubGlobal('window', globalThis);
    vi.stubGlobal('EventSource', Stream);
  });
  afterEach(() => {
    stop();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('coalesces a burst by scope, waiting for an earlier fetch without cancelling it', () => {
    const { client, refresh, stream } = start();
    expect(stream.url).toBe('/api/families/9/events?user=2');
    vi.spyOn(client, 'isFetching').mockReturnValueOnce(1);
    stream.hint('shopping');
    stream.hint('shopping');
    tick(250);
    expect(refresh).not.toHaveBeenCalled();
    tick(250);
    expect(refresh.mock.calls.map(([filter]) => filter?.queryKey)).toEqual([['homes', 2, 9]]);
    refresh.mockClear();
    stream.hint('calendars');
    stream.hint('entries');
    tick(250);
    expect(refresh.mock.calls.map(([filter]) => filter?.queryKey)).toEqual([
      ['calendars', 2, 9], ['entries', 2, 9], ['browse', 9],
    ]);
  });

  it('avoids periodic reads until the five-minute reconciliation on a healthy stream', () => {
    const { stream, refresh } = start();
    stream.hint('all');
    tick(250);
    refresh.mockClear();
    for (let i = 0; i < 14; i++) { tick(20_000); stream.pulse(); }
    expect(refresh).not.toHaveBeenCalled();
    tick(20_000);
    expect(refresh).toHaveBeenCalledTimes(6);
    expect(Stream.opened).toHaveLength(1);
  });

  it('stops while hidden, catches up on return and ignores obsolete events', () => {
    const { stream, refresh } = start();
    stream.hint('entries');
    visibility(true);
    expect(stream.closed).toBe(true);
    tick(600_000);
    expect(refresh).not.toHaveBeenCalled();
    visibility(false);
    expect(Stream.opened).toHaveLength(2);
    Stream.opened[1].hint('all');
    tick(250);
    expect(refresh).toHaveBeenCalledTimes(6);
    refresh.mockClear();
    stream.hint('shopping');
    stop();
    Stream.opened[1].hint('all');
    tick(600_000);
    expect(refresh).not.toHaveBeenCalled();
    expect(Stream.opened).toHaveLength(2);
  });

  it('checks membership promptly on first refusal without hammering the API on retries', () => {
    const { stream, refresh } = start();
    stream.onerror!();
    tick(250);
    expect(refresh.mock.calls.map(([filter]) => filter?.queryKey)).toEqual([['families', 2]]);
    tick(5000);
    Stream.opened[1].onerror!();
    tick(250);
    expect(refresh).toHaveBeenCalledTimes(1);
  });

  it('checks membership and keeps polling without EventSource', () => {
    vi.stubGlobal('EventSource', undefined);
    const { refresh } = start();
    tick(250);
    expect(refresh.mock.calls.map(([filter]) => filter?.queryKey)).toEqual([['families', 2]]);
    refresh.mockClear();
    tick(60_000);
    expect(refresh).toHaveBeenCalledTimes(12);
    expect(Stream.opened).toHaveLength(0);
  });

  it('detects a silent stream and retries a closed connection with backoff', () => {
    const { stream, refresh } = start();
    stream.hint('all');
    tick(250);
    refresh.mockClear();
    tick(45_000);
    expect(stream.closed).toBe(true);
    expect(refresh).toHaveBeenCalledTimes(6);
    tick(5000);
    Stream.opened[1].onerror!();
    tick(9500);
    expect(Stream.opened).toHaveLength(2);
    tick(500);
    expect(Stream.opened).toHaveLength(3);
  });
});
