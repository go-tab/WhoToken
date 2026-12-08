import type { Envelope } from './types';

// 所有接口都挂在 /whotoken 基座下：调用方传入的 path 必须自带 /whotoken 前缀。
interface ApiOptions {
  method?: string;
  body?: unknown;
}

export async function api<T>(path: string, options: ApiOptions = {}): Promise<T> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' };
  const response = await fetch(path, {
    method: options.method || 'GET',
    headers,
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
  });
  const text = await response.text();
  let payload: Envelope<T> | null = null;
  if (text) payload = JSON.parse(text) as Envelope<T>;
  if (!response.ok) throw new Error(payload?.message || `HTTP ${response.status}`);
  if (!payload) throw new Error('服务返回空响应');
  return payload.data;
}
