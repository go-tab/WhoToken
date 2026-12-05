export type ConfigSource = 'yaml' | 'sqlite';

export interface PortalView {
  name: string;
  display_name: string;
  category: string;
  kind: string;
  source: ConfigSource;
  enabled: boolean;
  base_url: string;
  introspect_path: string;
  third_type: string;
  tenant_id: string;
  timeout_ms: number;
  extra_json: string;
}

export interface PortalDraft {
  name: string;
  display_name: string;
  category: string;
  kind: string;
  base_url: string;
  introspect_path: string;
  third_type: string;
  tenant_id: string;
  timeout_ms: string;
  enabled: boolean;
  extra_json: string;
}

export interface PortalAPI {
  id: number;
  portal_name: string;
  name: string;
  display_name: string;
  purpose: string;
  method: string;
  path: string;
  headers_json: string;
  body_template: string;
  description: string;
  enabled: boolean;
  sort_order: number;
  updated_at: string;
}

export interface APIDraft {
  name: string;
  display_name: string;
  purpose: string;
  method: string;
  path: string;
  headers_json: string;
  body_template: string;
  description: string;
  enabled: boolean;
  sort_order: string;
}

export interface PortalAPIsData {
  portal: PortalView;
  apis: PortalAPI[];
}

export interface DebugResult {
  status: number;
  elapsed_ms: number;
  request_preview: string;
  body: string;
  truncated: boolean;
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
