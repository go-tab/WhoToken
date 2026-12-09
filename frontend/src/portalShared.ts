import type { APIDraft, ConfigSource, PortalAPI, PortalDraft, PortalView } from './types';

export function sourceLabel(source: ConfigSource): string {
  return source === 'yaml' ? '默认' : '自定义';
}

// 与后端 portal.TokenParam 一致：第一个 query: 来源的参数名就是 A 用的令牌参数。
export function tokenParamOf(portal: PortalView | null): string {
  if (!portal) return 'jeecgtoken';
  for (const raw of portal.token_sources || []) {
    const parts = raw.toLowerCase().trim().split(':', 2);
    if (parts[0] === 'query' && parts[1]) return parts[1];
  }
  return 'jeecgtoken';
}

// 选中接口以 URL 的 ?api=<接口标识> 为唯一真源：刷新、分享、前进/后退都锁定同一条接口。
export const API_QUERY_KEY = 'api';

export function readSelectedAPI(): string {
  return new URLSearchParams(window.location.search).get(API_QUERY_KEY) || '';
}

export function writeSelectedAPI(name: string, replace: boolean): void {
  const current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
  const url = new URL(window.location.href);
  if (name) {
    url.searchParams.set(API_QUERY_KEY, name);
  } else {
    url.searchParams.delete(API_QUERY_KEY);
  }
  const next = `${url.pathname}${url.search}${url.hash}`;
  if (next === current) return;
  if (replace) {
    window.history.replaceState(null, '', next);
  } else {
    window.history.pushState(null, '', next);
  }
}

// 新增接口时给两段脚本填好可直接跑通的默认值，页面作者按需改。
export const DEFAULT_REQUEST_SCRIPT = `function build(request, ctx) {
  // 约定：A 在 URL 上带 <ctx.token_param>=<JWT>，这里取出来组装这一条接口。
  var token = (request.query || {})[ctx.token_param] || ctx.token || '';
  return {
    token: token,
    method: ctx.method,
    path: ctx.path,
    headers: ctx.headers,
    body: ctx.body
  };
}`;

export const DEFAULT_RESPONSE_SCRIPT = `function handle(response, ctx) {
  // 把这一条接口的返回值加工成 B 需要的形状。
  return response.parsed;
}`;

// 开户规则示例：与后端 portal.DefaultAccountRule 一致，只使用中性的常用字段名。
// 用户按自己组织架构改字段名即可，不需要改程序。
export const DEFAULT_ACCOUNT_RULE = `function account(ctx) {
  var id = ctx.identity || {};
  var name = id.username || '';
  var display = id.display_name || id.realname || name || '';
  var out = {
    username: name,
    display_name: display,
    source: 'external-portal',
    status: 'active',
    portal: ctx.portal || '',
    account_scene: ctx.account_scene || ''
  };
  if (id.org_code) { out.org_code = id.org_code; }
  if (id.org_name) { out.org_name = id.org_name; }
  if (id.email) { out.email = id.email; }
  if (id.external_id) { out.external_id = id.external_id; }
  if (id.depart_ids) {
    var parts = String(id.depart_ids).split(',');
    var ids = [];
    for (var i = 0; i < parts.length; i++) {
      var part = parts[i].replace(/^\\s+|\\s+$/g, '');
      if (part) { ids.push(part); }
    }
    out.department_ids = ids;
  }
  if (id.roles) {
    out.roles = (typeof id.roles === 'string') ? [id.roles] : id.roles;
  }
  return out;
}`;

export const DEFAULT_ACCOUNT_MAPPING = `{
  "username": "username",
  "display_name": "display_name",
  "org_code": "org_code",
  "org_name": "org_name",
  "department_ids": "depart_ids",
  "roles": "roles",
  "portal": "portal",
  "source": "固定值::external-portal",
  "status": "固定值::active"
}`;

export const SCRIPT_CONTRACT = `接口登记是双层定义：
对标接口 reference_path = 模板给出的标准功能点路径（现场改名也不变）；
实际接口 base_url（留空跟随实例 host）+ path = 运行时真正请求的地址，含 host。
默认「对标接口模式」：实际路径取对标路径，host 取实例 base_url。
现场为安全原因改了 API 名称或换了主机时，切到「自定义实际地址」。

请求环节 build(request, ctx) 返回：
{
  token: '从 request 里取出的令牌',
  method: 'GET',
  path: '/相对路径/{token}',
  base_url: '',            可选：覆盖这一条接口的实际 host，留空沿用登记/实例
  headers: {},
  body: ''
}
ctx: { portal, base_url, instance_base_url, reference_path, token, token_param,
       token_source, third_type, tenant_id, name, method, path, headers, body, targets }
       base_url 是这一条接口生效的 host（接口级覆盖优先，否则实例 host）。

结果环节 handle(response, ctx) 返回任意 JSON：
response: { name, display_name, status, elapsed_ms, body, parsed, error }

留空脚本时：C 直接用登记的 method/path/headers/body 发请求，
接口返回值原样放进 apis 列表。所有接口按 sort_order 顺序逐个请求，
结果列表直接交给 B，B 放进页面变量池。`;

export function parseTargets(value: string): string[] {
  const seen = new Set<string>();
  for (const part of value.split(/[,，\s]+/)) {
    const target = part.trim().toLowerCase();
    if (target) seen.add(target);
  }
  return Array.from(seen).slice(0, 16);
}

// 用函数式替换，避免令牌里出现 $& / $1 这类字符时被当成替换模式解释。
export function replacePlaceholders(text: string, token: string, thirdType: string, tenantId: string): string {
  return text
    .replace(/\{token\}/g, () => token)
    .replace(/\{thirdType\}/g, () => thirdType)
    .replace(/\{tenantId\}/g, () => tenantId);
}

// 实际接口 host：接口级覆盖优先，留空跟随实例 base_url。
export function effectiveBaseURL(portal: PortalView | null, draft: APIDraft): string {
  return (draft.base_url.trim() || portal?.base_url || '').replace(/\/+$/, '');
}

export function urlText(base: string, method: string, path: string, thirdType: string, tenantId: string): string {
  const replaced = replacePlaceholders(path.trim() || '/', '<JWT>', thirdType, tenantId);
  return `${method} ${base || '<实例 host 未配置>'}/${replaced.replace(/^\/+/, '')}`;
}

// 对标接口按实例 host 展示，实际接口按生效 host 展示，一眼看出 host 与路径差异。
export function urlPair(portal: PortalView | null, draft: APIDraft): { reference: string; actual: string } {
  const thirdType = portal?.third_type || 'dataportal';
  const tenantId = portal?.tenant_id || '0';
  const instanceBase = (portal?.base_url || '').replace(/\/+$/, '');
  return {
    reference: urlText(instanceBase, draft.method, draft.reference_path, thirdType, tenantId),
    actual: urlText(effectiveBaseURL(portal, draft), draft.method, draft.path, thirdType, tenantId),
  };
}

export function previewOf(portal: PortalView | null, draft: APIDraft): string {
  if (!portal) return '载入实例后显示请求预览。';
  const thirdType = portal.third_type || 'dataportal';
  const tenantId = portal.tenant_id || '0';
  const base = effectiveBaseURL(portal, draft);
  const path = replacePlaceholders(draft.path.trim() || '/', '<JWT>', thirdType, tenantId);
  let text = `${draft.method} ${base || '<实例 host 未配置>'}/${path.replace(/^\/+/, '')}`;
  try {
    const headers = JSON.parse(draft.headers_json || '{}') as Record<string, string>;
    for (const [key, value] of Object.entries(headers).sort(([a], [b]) => a.localeCompare(b))) {
      text += `\n${key}: ${replacePlaceholders(value, '<JWT>', thirdType, tenantId)}`;
    }
  } catch {
    text += '\n（请求头不是合法的 JSON 对象，请先修正）';
  }
  const body = replacePlaceholders(draft.body_template, '<JWT>', thirdType, tenantId);
  if (body) text += `\n\n${body}`;
  return text;
}

// 服务端返回的请求/响应信息里令牌一律是 <JWT>；这里只在本机浏览器把它还原成
// 用户刚填的内容，便于逐字核对，不会把明文写回服务端、日志或响应体。
export function displayRequestValue(text: string, token: string, showToken: boolean): string {
  const value = token.trim();
  if (!text || !showToken || !value) return text || '';
  return text.split('<JWT>').join(value);
}

// 请求头 / 响应头按 key 排序成可读文本；空对象给一句占位说明。
export function formatHeaders(headers: Record<string, string> | null | undefined, emptyText = '（无）'): string {
  const entries = Object.entries(headers || {}).sort(([a], [b]) => a.localeCompare(b));
  if (!entries.length) return emptyText;
  return entries.map(([key, value]) => `${key}: ${String(value)}`).join('\n');
}

export interface LiveRequest {
  method: string;
  url: string;
  line: string;
  detail: string;
  error: string;
}

// 按接口登记在本机拼出「这一刻真正会发出的地址」：令牌每敲一个字符就重算一次。
// path 里的 {token} 按 URL 编码，header / body 里的 {token} 原样显示，与后端一致。
export function composeLiveRequest(
  portal: PortalView | null,
  item: PortalAPI,
  token: string,
  showToken: boolean,
): LiveRequest {
  const value = token.trim();
  const reveal = showToken && value !== '';
  const pathToken = reveal ? encodeURIComponent(value) : '<JWT>';
  const plainToken = reveal ? value : '<JWT>';
  const thirdType = portal?.third_type || 'dataportal';
  const tenantId = portal?.tenant_id || '0';
  const base = (item.base_url.trim() || portal?.base_url || '').replace(/\/+$/, '');
  const path = replacePlaceholders(item.path.trim() || '/', pathToken, thirdType, tenantId);
  const host = base || '<实例 host 未配置>';
  const url = `${host}/${path.replace(/^\/+/, '')}`;
  const method = item.method || 'GET';
  const line = `${method} ${url}`;

  let headerLines = '';
  let error = '';
  try {
    const parsed = JSON.parse(item.headers_json || '{}') as Record<string, string>;
    headerLines = Object.entries(parsed)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([key, raw]) => `${key}: ${replacePlaceholders(String(raw), plainToken, thirdType, tenantId)}`)
      .join('\n');
  } catch {
    error = '请求头不是合法的 JSON 对象，请到「接口配置」页修正。';
  }
  const body = replacePlaceholders(item.body_template || '', plainToken, thirdType, tenantId);
  const detail = [headerLines, body].filter(Boolean).join('\n\n');
  return { method, url, line, detail, error };
}

export function emptyAPIDraft(path: string, sortOrder: number): APIDraft {
  return {
    name: '',
    display_name: '',
    purpose: '自定义',
    targets: '',
    method: 'GET',
    path,
    reference_path: path,
    base_url: '',
    actual_mode: 'reference',
    headers_json: '{}',
    body_template: '',
    request_script: DEFAULT_REQUEST_SCRIPT,
    response_script: DEFAULT_RESPONSE_SCRIPT,
    description: '',
    enabled: true,
    sort_order: String(sortOrder),
  };
}

// 实际接口与对标接口一致、且没有单独覆盖 host 时，就是默认的「对标接口模式」。
export function draftFromAPI(item: PortalAPI): APIDraft {
  const referencePath = item.reference_path || item.path;
  const custom = item.path.trim() !== referencePath.trim() || item.base_url.trim() !== '';
  return {
    name: item.name,
    display_name: item.display_name,
    purpose: item.purpose,
    targets: item.targets.join(', '),
    method: item.method,
    path: item.path,
    reference_path: referencePath,
    base_url: item.base_url,
    actual_mode: custom ? 'custom' : 'reference',
    headers_json: item.headers_json,
    body_template: item.body_template,
    request_script: item.request_script,
    response_script: item.response_script,
    description: item.description,
    enabled: item.enabled,
    sort_order: String(item.sort_order),
  };
}

// 提交时把页面草稿转成后端 APIInput；actual_mode 只是页面状态，不入库。
export function apiBodyFrom(draft: APIDraft) {
  return {
    name: draft.name,
    display_name: draft.display_name,
    purpose: draft.purpose,
    targets: parseTargets(draft.targets),
    method: draft.method,
    path: draft.path,
    reference_path: draft.reference_path,
    base_url: draft.base_url,
    headers_json: draft.headers_json,
    body_template: draft.body_template,
    request_script: draft.request_script,
    response_script: draft.response_script,
    description: draft.description,
    enabled: draft.enabled,
    sort_order: Number(draft.sort_order) || 0,
  };
}

export function portalBodyFrom(draft: PortalDraft) {
  return {
    ...draft,
    token_sources: draft.token_sources
      .split(/[,，\s]+/)
      .map((item) => item.trim().toLowerCase())
      .filter(Boolean),
    timeout_ms: Number(draft.timeout_ms) || 5000,
  };
}

export function prettyText(value: unknown): string {
  if (typeof value === 'string') {
    try {
      return JSON.stringify(JSON.parse(value), null, 2);
    } catch {
      return value || '（空响应）';
    }
  }
  if (value === null || value === undefined) return '（无输出）';
  if (typeof value === 'object') return JSON.stringify(value, null, 2);
  return String(value);
}

export function identityText(value: unknown): string {
  if (value === undefined || value === null || value === '') return '—';
  if (Array.isArray(value)) {
    const parts = value.map((item) => identityText(item)).filter((item) => item !== '—');
    return parts.length ? parts.join('、') : '—';
  }
  if (typeof value === 'object') return JSON.stringify(value);
  return String(value);
}
