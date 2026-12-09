import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from './api';
import { isPortalUntested, sortPortalsForNav } from './portalMeta';
import type { ConfigSource, PortalDraft, PortalView } from './types';

interface PortalsData { portals: PortalView[] }

interface Props {
  onOpen: (name: string) => void;
  onPortalsChanged?: () => void;
}

function sourceLabel(source: ConfigSource): string {
  return source === 'yaml' ? '默认' : '自定义';
}

function emptyDraft(): PortalDraft {
  return {
    name: '',
    display_name: '',
    category: 'jeecgboot',
    kind: 'jeecg',
    base_url: '',
    introspect_path: '/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}',
    token_sources: 'query:jeecgtoken',
    third_type: '',
    tenant_id: '',
    timeout_ms: '5000',
    enabled: true,
    tested: true,
    extra_json: '{}',
    account_mode: 'none',
    account_rule: '',
    account_mapping: '{}',
  };
}

// 详情页也复用这一份转换，保证实例信息编辑字段与清单页完全一致。
export function draftFromPortal(portal: PortalView): PortalDraft {
  return {
    name: portal.name,
    display_name: portal.display_name,
    category: portal.category,
    kind: portal.kind,
    base_url: portal.base_url,
    introspect_path: portal.introspect_path,
    token_sources: portal.token_sources.join(', '),
    third_type: portal.third_type,
    tenant_id: portal.tenant_id,
    timeout_ms: String(portal.timeout_ms),
    enabled: portal.enabled,
    tested: portal.tested,
    extra_json: portal.extra_json,
    account_mode: portal.account_mode || 'none',
    account_rule: portal.account_rule || '',
    account_mapping: portal.account_mapping || '{}',
  };
}

export default function PortalListPage({ onOpen, onPortalsChanged }: Props) {
  const [portals, setPortals] = useState<PortalView[]>([]);
  const [status, setStatus] = useState('尚未载入配置');
  const [globalError, setGlobalError] = useState('');
  const [draft, setDraft] = useState<PortalDraft | null>(null);
  const [draftOriginalName, setDraftOriginalName] = useState('');
  // 默认（YAML）实例只读：编辑时改用 POST 写一条自定义配置，同名即覆盖默认，改名即另存新实例。
  const [draftSource, setDraftSource] = useState<ConfigSource | null>(null);
  const [saving, setSaving] = useState(false);
  const orderedPortals = useMemo(() => sortPortalsForNav(portals), [portals]);

  const loadPortals = useCallback(async () => {
    setStatus('载入中…');
    setGlobalError('');
    try {
      const data = await api<PortalsData>('/whotoken/v1/portals');
      setPortals(data.portals);
      setStatus(data.portals.length ? `已载入 ${data.portals.length} 个实例` : '还没有配置');
    } catch (err) {
      setStatus('载入失败');
      setGlobalError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useEffect(() => {
    void loadPortals();
  }, [loadPortals]);

  const clearDraft = () => {
    setDraft(null);
    setDraftOriginalName('');
    setDraftSource(null);
  };

  const updateDraft = (field: keyof PortalDraft, value: string | boolean) => {
    setDraft((prev) => (prev ? { ...prev, [field]: value } : prev));
  };

  const saveDraft = async () => {
    if (!draft) return;
    setSaving(true);
    setGlobalError('');
    try {
      const tokenSources = draft.token_sources
        .split(/[,，\s]+/)
        .map((item) => item.trim().toLowerCase())
        .filter(Boolean);
      const body = { ...draft, token_sources: tokenSources, timeout_ms: Number(draft.timeout_ms) || 5000 };
      if (draftOriginalName && draftSource !== 'yaml') {
        // 自定义实例走 PUT；请求体 name 不同即改名，后端会一并迁移该实例的接口。
        await api<PortalView>(`/whotoken/v1/portals/${encodeURIComponent(draftOriginalName)}`, { method: 'PUT', body });
      } else {
        // 新增，或基于默认实例另存：同名覆盖默认配置，改名则生成新实例，默认 YAML 文件不动。
        await api<PortalView>('/whotoken/v1/portals', { method: 'POST', body });
      }
      clearDraft();
      await loadPortals();
      onPortalsChanged?.();
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const deleteByName = async (name: string) => {
    if (!window.confirm(`删除自定义配置「${name}」？若为同名覆盖，删除后默认配置会重新生效。`)) return;
    setGlobalError('');
    try {
      await api(`/whotoken/v1/portals/${encodeURIComponent(name)}`, { method: 'DELETE' });
      await loadPortals();
      onPortalsChanged?.();
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : String(err));
    }
  };

  return (
    <div className="app">
      <header>
        <h1>WhoToken 调试台</h1>
        <p>配置清单：点击实例进入详情，管理该实例的接口并调试。</p>
      </header>

      <section className="card list-card">
        <div className="card-heading">
          <div>
            <h2>配置清单</h2>
            <span className="hint">同名配置只显示一条；自定义配置优先于默认配置</span>
          </div>
          <div className="toolbar">
            <button type="button" onClick={() => void loadPortals()}>重新载入</button>
            <button
              type="button"
              className="primary"
              onClick={() => { setDraft(emptyDraft()); setDraftOriginalName(''); setDraftSource(null); }}
            >
              新增
            </button>
          </div>
        </div>
        <p className="hint">{status}</p>
        {globalError && <p className="error">{globalError}</p>}
        {portals.length ? (
          <div className="table-scroll">
            <table className="config-table">
              <thead>
                <tr>
                  <th>实例名 / 显示名</th>
                  <th>分类标签</th>
                  <th>处理方式</th>
                  <th>来源</th>
                  <th>状态</th>
                  <th>服务地址</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {orderedPortals.map((portal) => (
                  <tr key={portal.name} className={isPortalUntested(portal) ? 'is-untested' : ''}>
                    <td>
                      <button
                        type="button"
                        className="link-button"
                        disabled={isPortalUntested(portal)}
                        title={isPortalUntested(portal) ? '未联调，暂不可进入；可先编辑配置' : portal.name}
                        onClick={() => onOpen(portal.name)}
                      >
                        {portal.name}
                      </button>
                      <div className="subtext">{portal.display_name || '—'}</div>
                    </td>
                    <td><span className="category-badge">{portal.category || '—'}</span></td>
                    <td><span className="portal-kind">{portal.kind}</span></td>
                    <td><span className={`source-badge ${portal.source}`}>{sourceLabel(portal.source)}</span></td>
                    <td>
                      <span className={`dot ${portal.enabled ? 'on' : ''}`} />
                      {portal.enabled ? '启用' : '停用'} · {portal.tested ? '已联调' : '未联调'}
                    </td>
                    <td className="address" title={portal.base_url}>{portal.base_url || '—'}</td>
                    <td>
                      <div className="row-actions">
                        <button
                          type="button"
                          disabled={isPortalUntested(portal)}
                          title={isPortalUntested(portal) ? '未联调，暂不可进入' : undefined}
                          onClick={() => onOpen(portal.name)}
                        >
                          进入详情
                        </button>
                        <button
                          type="button"
                          onClick={() => {
                            setDraft(draftFromPortal(portal));
                            setDraftOriginalName(portal.name);
                            setDraftSource(portal.source);
                          }}
                        >
                          编辑
                        </button>
                        {portal.source === 'sqlite' && (
                          <button type="button" onClick={() => void deleteByName(portal.name)}>删除</button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <p className="hint">暂无配置。点击「新增」创建一条。</p>
        )}
      </section>

      {draft && (
        <section className="card">
          <h2>{draftOriginalName ? `编辑配置：${draftOriginalName}` : '新增配置'}</h2>
          <p className="hint">实例名建议写成「平台族 + 版本 + 特殊配置」，例如 jeecg-3.8.3-dataportal；可直接改名，自定义实例的接口登记会一并迁移。编辑默认实例时不改名即同名覆盖，改名即另存为新实例。</p>
          <div className="form-grid">
            <label>实例名
              <input
                value={draft.name}
                onChange={(event) => updateDraft('name', event.target.value)}
                placeholder="jeecg-3.8.3-dataportal"
              />
            </label>
            <label>显示名
              <input value={draft.display_name} onChange={(event) => updateDraft('display_name', event.target.value)} placeholder="JeecgBoot 3.8.3 · 数据门户" />
            </label>
            <label>分类标签
              <input value={draft.category} onChange={(event) => updateDraft('category', event.target.value)} placeholder="jeecgboot / ruoyi" />
            </label>
            <label>处理方式
              <input value={draft.kind} onChange={(event) => updateDraft('kind', event.target.value)} placeholder="jeecg / ruoyi" />
            </label>
            <label>超时（毫秒）
              <input value={draft.timeout_ms} onChange={(event) => updateDraft('timeout_ms', event.target.value)} />
            </label>
            <label className="wide-field">验真基址
              <input value={draft.base_url} onChange={(event) => updateDraft('base_url', event.target.value)} placeholder="http://127.0.0.1:8080/jeecg-boot" />
            </label>
            <label className="wide-field">验真路径
              <input value={draft.introspect_path} onChange={(event) => updateDraft('introspect_path', event.target.value)} />
            </label>
            <label className="wide-field">令牌解析来源 token_sources
              <input
                value={draft.token_sources}
                onChange={(event) => updateDraft('token_sources', event.target.value)}
                placeholder="query:jeecgtoken, header:X-Access-Token, cookie:jeecgtoken"
              />
            </label>
            <p className="hint wide-field">聚合接口按此顺序从原始请求的 query / header / cookie 中取令牌。</p>
            <label>thirdType
              <input value={draft.third_type} onChange={(event) => updateDraft('third_type', event.target.value)} />
            </label>
            <label>tenantId
              <input value={draft.tenant_id} onChange={(event) => updateDraft('tenant_id', event.target.value)} />
            </label>
            <label className="wide-field">扩展字段 extra_json
              <textarea rows={3} value={draft.extra_json} onChange={(event) => updateDraft('extra_json', event.target.value)} />
            </label>
            <label className="wide-field">账号对接方式
              <select value={draft.account_mode} onChange={(event) => updateDraft('account_mode', event.target.value)}>
                <option value="none">不建号（默认，只验真）</option>
                <option value="mapped">按字段对照表生成用户信息表</option>
                <option value="rule">按开户规则脚本生成用户信息表</option>
              </select>
            </label>
            <p className="hint wide-field">开户规则与字段对照表在实例配置页填写；字段名自己配，换平台只改配置。</p>
            <label className="checkbox-field">
              <input
                type="checkbox"
                checked={draft.enabled}
                onChange={(event) => updateDraft('enabled', event.target.checked)}
              />
              启用该配置
            </label>
            <label className="checkbox-field">
              <input
                type="checkbox"
                checked={draft.tested}
                onChange={(event) => updateDraft('tested', event.target.checked)}
              />
              已联调（允许进入详情与调试台）
            </label>
          </div>
          <div className="actions">
            <button type="button" className="primary" disabled={saving} onClick={() => void saveDraft()}>
              {saving ? '保存中…' : '保存配置'}
            </button>
            <button type="button" onClick={clearDraft}>取消</button>
          </div>
        </section>
      )}
    </div>
  );
}
