export interface PortalView {
  name: string;
  kind: string;
  base_url: string;
  introspect_path: string;
  third_type: string;
  tenant_id: string;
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
