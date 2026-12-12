export class ApiError extends Error {
  constructor(public status: number, message: string) {
    super(message);
  }
}

export async function api<T>(path: string, options: RequestInit = {}): Promise<T> {
  const response = await fetch(path, {
    ...options,
    credentials: 'same-origin',
    headers: {
      ...(options.body ? { 'Content-Type': 'application/json' } : {}),
      ...options.headers,
    },
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) {
    if (response.status === 401 && path !== '/api/login') {
      window.dispatchEvent(new Event('scheduler:unauthorized'));
    }
    throw new ApiError(response.status, data.error || (response.status === 429 ? 'Слишком много запросов. Попробуйте через минуту.' : 'Не удалось выполнить запрос'));
  }
  return data as T;
}

export const jsonOptions = (method: string, body: unknown): RequestInit => ({
  method,
  body: JSON.stringify(body),
});
