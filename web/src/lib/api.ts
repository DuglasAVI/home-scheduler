import type { Item } from './outbox';
export class ApiError extends Error {
  constructor(public status: number, message: string, public current?: Item) {
    super(message);
  }
}

export async function api<T>(path: string, options: RequestInit = {}): Promise<T> {
  const controller = new AbortController();
  const timeout = window.setTimeout(() => controller.abort(), 12_000);
  const abort = () => controller.abort();
  options.signal?.addEventListener('abort', abort);
  let response: Response;
  let data;
  try {
    response = await fetch(path, {
      ...options,
      signal: controller.signal,
      credentials: 'same-origin',
      cache: 'no-store',
      headers: {
        ...(options.body ? { 'Content-Type': 'application/json' } : {}),
        ...options.headers,
      },
    });
    if (response.status === 204) data = {};
    else if (response.ok) data = await response.json();
    else data = await response.json().catch(() => ({}));
  } catch (error) {
    if (options.signal?.aborted) throw error;
    window.dispatchEvent(new Event('scheduler:offline'));
    throw new ApiError(0, 'Нет связи с сервером. Проверьте подключение.');
  } finally {
    clearTimeout(timeout);
    options.signal?.removeEventListener('abort', abort);
  }
  if (!response.ok) {
    if (response.status >= 500) window.dispatchEvent(new Event('scheduler:offline'));
    if (response.status === 401 && path !== '/api/login') {
      window.dispatchEvent(new Event('scheduler:unauthorized'));
    }
    throw new ApiError(response.status, data.error || (response.status === 429 ? 'Слишком много запросов. Попробуйте через минуту.' : 'Не удалось выполнить запрос'), data.current);
  }
  return data as T;
}

export const jsonOptions = (method: string, body: unknown): RequestInit => ({
  method,
  body: JSON.stringify(body),
});
