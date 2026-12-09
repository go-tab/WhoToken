export type ConfigSource = 'yaml' | 'sqlite';

// 单实例下的三个独立页面：实例配置 / 接口配置 / 调试台。
export type PortalSection = 'instance' | 'apis' | 'debug';

export interface PortalView {
  name: string;
  display_name: string;
  category: string;
  kind: string;
  source: ConfigSource;
  enabled: boolean;
  tested: boolean;
  base_url: string;
  introspect_path: string;
  token_sources: string[];
  third_type: string;
  tenant_id: string;
  timeout_ms: number;
  extra_json: string;
  account_mode: string;
  account_rule: string;
  account_mapping: string;
}

export interface PortalDraft {
  name: string;
  display_name: string;
  category: string;
  kind: string;
  base_url: string;
  introspect_path: string;
  token_sources: string;
  third_type: string;
  tenant_id: string;
  timeout_ms: string;
  enabled: boolean;
  tested: boolean;
  extra_json: string;
  account_mode: string;
  account_rule: string;
  account_mapping: string;
}

// 实际接口两种模式：默认用对标接口（模板功能点）；自定义时现场改路径 / host。
export type APIActualMode = 'reference' | 'custom';

// 每条接口的两个动态环节：请求组装脚本与结果处理脚本。
// reference_path 是模板的「对标接口」；base_url + path 是运行时的「实际接口」。
export interface PortalAPI {
  id: number;
  portal_name: string;
  name: string;
  display_name: string;
  purpose: string;
  targets: string[];
  method: string;
  path: string;
  reference_path: string;
  base_url: string;
  headers_json: string;
  body_template: string;
  request_script: string;
  response_script: string;
  description: string;
  enabled: boolean;
  sort_order: number;
  updated_at: string;
}

export interface APIDraft {
  name: string;
  display_name: string;
  purpose: string;
  targets: string;
  method: string;
  path: string;
  reference_path: string;
  base_url: string;
  actual_mode: APIActualMode;
  headers_json: string;
  body_template: string;
  request_script: string;
  response_script: string;
  description: string;
  enabled: boolean;
  sort_order: string;
}

export interface PortalAPIsData {
  portal: PortalView;
  token_param: string;
  apis: PortalAPI[];
}

// 调试台按实例暂存的门户令牌：saved=false 表示该实例没有存储；expires_at 为毫秒时间戳。
export interface DebugTokenView {
  saved: boolean;
  token: string;
  token_param: string;
  expires_at: number;
}

// 单接口跑完的结果；output 是结果脚本加工后的内容。
export interface APIRunResult {
  name: string;
  display_name: string;
  targets: string[];
  status: number;
  elapsed_ms: number;
  request_method: string;
  request_url: string;
  request_headers: Record<string, string>;
  request_body: string;
  response_headers: Record<string, string>;
  request_preview: string;
  body: string;
  output: unknown;
  truncated: boolean;
  error: string;
}

export interface AggregateResult {
  portal: { name: string; display_name: string; kind: string } | null;
  token_source: string;
  strip_query: string[];
  identity: Record<string, unknown> & Partial<Identity>;
  apis: APIRunResult[];
}

export interface Identity {
  valid: boolean;
  username?: string;
  realname?: string;
  org_code?: string;
  org_name?: string;
  depart_ids?: string;
  roles?: string[];
  reason?: string;
}

export interface Envelope<T> {
  code: number | string;
  message: string;
  data: T;
}

// 权限模式：admin 可管理账户，user 只使用调试台。
export type UserRole = 'admin' | 'user';

export interface SessionView {
  authenticated: boolean;
  username?: string;
  role?: UserRole;
  /** true=必须浏览器登录；false=登录页自动填入并提交 admin/admin9986 */
  web_login_required: boolean;
}

export interface UserView {
  username: string;
  role: UserRole;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}
