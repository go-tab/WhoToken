import type { Envelope } from './types';

export async function api<T>(path: string, serviceToken: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' };
  if (serviceToken.trim()) headers.Authorization = `Bearer ${serviceToken.trim()}`;
  const response = await fetch(path, {
    method: body === undefined ? 'GET' : 'POST',
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const payload = (await response.json()) as Envelope<T>;
  if (!response.ok) throw new Error(payload.message || `HTTP ${response.status}`);
  return payload.data;
}
