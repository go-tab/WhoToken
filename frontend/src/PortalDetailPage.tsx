import { useCallback, useEffect, useState } from 'react';
import { api } from './api';
import type { APIDraft, ConfigSource, DebugResult, Identity, PortalAPI, PortalAPIsData, PortalView } from './types';

interface Props {
  portalName: string;
  onBack: () => void;
}

interface FlowStep {
  title: string;
  detail: string;
}

interface PortalFlow {
  label: string;
  intro: string;
  steps: FlowStep[];
}

const FLOWS: Record<string, PortalFlow> = {
  jeecg: {
    label: 'JeecgBoot 令牌验真',
    intro: 'JeecgBoot 把登录态放在 JWT 里；WhoToken 把 JWT 放进门户验真路径，让门户自己判定这个令牌是谁。',
    steps: [
      { title: '读取服务地址', detail: '从配置清单拿到服务地址与验真路径；默认配置只读，自定义配置可编辑。' },
      { title: '填充路径占位符', detail: '用 URL 转义后的 token、thirdType、tenantId 替换 {token}、{thirdType}、{tenantId}。' },
      { title: '后端发起 GET', detail: 'WhoToken 后端带超时请求 JeecgBoot；令牌只用于本次请求，不写入日志。' },
      { title: '解析响应并归一', detail: 'success/code 决定令牌是否有效，userInfo 映射为 username、realname、orgCode、departIds、roles。' },
    ],
  },
  ruoyi: {
    label: 'RuoYi Bearer 验真',
    intro: 'RuoYi 的令牌不进 URL，而是放在 Authorization 请求头里调用 /getInfo。',
    steps: [
      { title: '读取服务地址', detail: '从 base_url 拼接验真路径；RuoYi 默认路径是 /getInfo。' },
      { title: '设置 Bearer 头', detail: '把门户令牌放进 Authorization: Bearer <JWT>，不拼到 URL 里。' },
      { title: '后端发起 GET', detail: 'WhoToken 后端带超时请求 RuoYi；令牌不会出现在页面地址或日志里。' },
      { title: '解析响应并归一', detail: 'code 决定有效性，user.userName、nickName、dept、roles 映射为统一身份字段。' },
    ],
  },
};

const FALLBACK_FLOW: PortalFlow = {
  label: '通用验真',
  intro: '当前处理方式还没有专属流程说明，页面按服务端插件的默认行为展示。',
  steps: [
    { title: '读取平台配置', detail: '平台清单来自配置清单；具体请求方式由服务端对应插件决定。' },
    { title: '提交令牌', detail: '令牌通过 POST /v1/introspect 交给 WhoToken 后端，不在浏览器直接请求门户。' },
    { title: '查看结果', detail: '后端返回归一身份；valid=false 时 reason 说明门户为什么拒绝。' },
  ],
};

function flowFor(kind: string): PortalFlow {
  return FLOWS[kind] || FALLBACK_FLOW;
}

function sourceLabel(source: ConfigSource): string {
  return source === 'yaml' ? '默认' : '自定义';
}

// 选中接口以 URL 的 ?api=<接口标识> 为唯一真源：刷新、分享、前进/后退都锁定同一条接口。
const API_QUERY_KEY = 'api';

function readSelectedAPI(): string {
  return new URLSearchParams(window.location.search).get(API_QUERY_KEY) || '';
}

// 只改地址栏，不派发 popstate；界面同步由调用方 applySelection 完成，
// 浏览器原生前进/后退由 popstate 监听同步，避免两处互相触发。
function writeSelectedAPI(name: string, replace: boolean): void {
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

function emptyAPIDraft(path: string): APIDraft {
  return {
    name: '',
    display_name: '',
    purpose: '自定义',
    method: 'GET',
    path,
    headers_json: '{}',
    body_template: '',
    description: '',
    enabled: true,
    sort_order: '0',
  };
}

function draftFromAPI(item: PortalAPI): APIDraft {
  return {
    name: item.name,
    display_name: item.display_name,
    purpose: item.purpose,
    method: item.method,
    path: item.path,
    headers_json: item.headers_json,
    body_template: item.body_template,
    description: item.description,
    enabled: item.enabled,
    sort_order: String(item.sort_order),
  };
}

function replacePlaceholders(text: string, token: string, thirdType: string, tenantId: string): string {
  return text
    .replace(/\{token\}/g, token)
    .replace(/\{thirdType\}/g, thirdType)
    .replace(/\{tenantId\}/g, tenantId);
}

function previewOf(portal: PortalView | null, draft: APIDraft): string {
  if (!portal) return '载入实例后显示请求预览。';
  const thirdType = portal.third_type || 'dataportal';
  const tenantId = portal.tenant_id || '0';
  const base = portal.base_url.replace(/\/+$/, '');
  const path = replacePlaceholders(draft.path.trim() || '/', '<JWT>', thirdType, tenantId);
  let text = `${draft.method} ${base}/${path.replace(/^\/+/, '')}`;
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

export default function PortalDetailPage({ portalName, onBack }: Props) {
  const [portal, setPortal] = useState<PortalView | null>(null);
  const [apis, setApis] = useState<PortalAPI[]>([]);
  const [selectedName, setSelectedName] = useState(readSelectedAPI);
  const [draft, setDraft] = useState<APIDraft | null>(null);
  const [draftOriginalName, setDraftOriginalName] = useState('');
  const [status, setStatus] = useState('尚未载入接口');
  const [globalError, setGlobalError] = useState('');
  const [saving, setSaving] = useState(false);
  const [token, setToken] = useState('');
  const [identity, setIdentity] = useState<Identity | null>(null);
  const [debugResult, setDebugResult] = useState<DebugResult | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState<'introspect' | 'debug' | ''>('');

  // 选中态只从 URL 派生；界面同步统一走这里，避免 state 与地址栏各写一份。
  const applySelection = useCallback((name: string, list: PortalAPI[]) => {
    const found = list.find((item) => item.name === name) || (name ? undefined : list[0]);
    setSelectedName(found?.name || '');
    setDraft(found ? draftFromAPI(found) : null);
    setDraftOriginalName(found?.name || '');
    setIdentity(null);
    setDebugResult(null);
    setError('');
  }, []);

  const load = useCallback(async (preferredName?: string) => {
    setStatus('载入中…');
    setGlobalError('');
    try {
      const data = await api<PortalAPIsData>(`/v1/portals/${encodeURIComponent(portalName)}/apis`);
      setPortal(data.portal);
      setApis(data.apis);
      const wanted = preferredName ?? readSelectedAPI();
      const chosen = data.apis.find((item) => item.name === wanted) || data.apis[0];
      const chosenName = chosen?.name || '';
      // URL 指向不存在的接口时回退到第一条并修正地址，保证分享出去的链接始终有效。
      writeSelectedAPI(chosenName, true);
      applySelection(chosenName, data.apis);
      setStatus(data.apis.length ? `已载入 ${data.apis.length} 个接口` : '还没有接口，点击「新增」创建');
    } catch (err) {
      setStatus('载入失败');
      setGlobalError(err instanceof Error ? err.message : String(err));
    }
  }, [portalName, applySelection]);

  useEffect(() => {
    void load();
  }, [portalName, load]);

  // 浏览器前进/后退（以及 App 路由切换派发的 popstate）都按地址栏还原选中接口。
  useEffect(() => {
    const onChange = () => applySelection(readSelectedAPI(), apis);
    window.addEventListener('popstate', onChange);
    return () => window.removeEventListener('popstate', onChange);
  }, [apis, applySelection]);

  const selectAPI = (name: string) => {
    if (!apis.some((item) => item.name === name)) return;
    writeSelectedAPI(name, false);
    applySelection(name, apis);
  };

  const openCreate = () => {
    // 新增态不选中已有接口，地址栏不带 ?api=；刷新会回到列表首条。
    writeSelectedAPI('', false);
    setSelectedName('');
    setDraft(emptyAPIDraft(portal?.introspect_path || '/'));
    setDraftOriginalName('');
    setGlobalError('');
  };

  const cancelDraft = () => {
    const first = draftOriginalName
      ? apis.find((item) => item.name === draftOriginalName)
      : apis[0];
    const name = first?.name || '';
    writeSelectedAPI(name, true);
    applySelection(name, apis);
  };

  const updateDraft = (field: keyof APIDraft, value: string | boolean) => {
    setDraft((prev) => (prev ? { ...prev, [field]: value } : prev));
  };

  const saveDraft = async () => {
    if (!draft) return;
    setSaving(true);
    setGlobalError('');
    try {
      const body = { ...draft, sort_order: Number(draft.sort_order) || 0 };
      if (draftOriginalName) {
        await api<PortalAPI>(`/v1/portals/${encodeURIComponent(portalName)}/apis/${encodeURIComponent(draftOriginalName)}`, {
          method: 'PUT',
          body,
        });
      } else {
        await api<PortalAPI>(`/v1/portals/${encodeURIComponent(portalName)}/apis`, { method: 'POST', body });
      }
      await load(body.name);
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const deleteSelected = async () => {
    if (!draftOriginalName) return;
    if (!window.confirm(`删除接口「${draftOriginalName}」？`)) return;
    setGlobalError('');
    try {
      await api(`/v1/portals/${encodeURIComponent(portalName)}/apis/${encodeURIComponent(draftOriginalName)}`, {
        method: 'DELETE',
      });
      await load();
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : String(err));
    }
  };

  const withToken = (): string | null => {
    const value = token.trim();
    if (!value) {
      setError('请填写当前实例的令牌。');
      return null;
    }
    setError('');
    return value;
  };

  const runIntrospect = async () => {
    const value = withToken();
    if (!value) return;
    setBusy('introspect');
    setIdentity(null);
    setDebugResult(null);
    try {
      const data = await api<Identity>('/v1/introspect', {
        method: 'POST',
        body: { portal: portalName, jeecgtoken: value },
      });
      setIdentity(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy('');
    }
  };

  const runDebug = async () => {
    const value = withToken();
    if (!value) return;
    if (!draftOriginalName) {
      setError('请先保存接口，再调用所选接口。');
      return;
    }
    setBusy('debug');
    setIdentity(null);
    setDebugResult(null);
    try {
      const data = await api<DebugResult>(
        `/v1/portals/${encodeURIComponent(portalName)}/apis/${encodeURIComponent(draftOriginalName)}/debug`,
        { method: 'POST', body: { token: value } },
      );
      setDebugResult(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy('');
    }
  };

  const flow = portal ? flowFor(portal.kind) : null;
  const preview = draft ? previewOf(portal, draft) : '';

  return (
    <div className="app">
      <header>
        <h1>WhoToken 调试台</h1>
        <p>单实例详情：左侧管理接口列表，右侧编辑接口并调试。</p>
      </header>
      <div className="layout detail-layout">
        <aside className="sidebar">
          <section className="side-card">
            <div className="toolbar">
              <button type="button" onClick={onBack}>返回清单</button>
              <button type="button" className="primary" onClick={openCreate}>新增</button>
            </div>
            <p className="hint">{status}</p>
            {globalError && <p className="error">{globalError}</p>}
          </section>
          <nav className="portal-nav">
            <h2>接口列表</h2>
            <p className="hint">验真、身份、组织等接口都可以新增。</p>
            {apis.length ? (
              <div className="api-list">
                {apis.map((item) => (
                  <button
                    key={item.name}
                    type="button"
                    className={`api-item ${item.name === selectedName && draftOriginalName ? 'active' : ''}`}
                    onClick={() => selectAPI(item.name)}
                  >
                    <span className="api-main">
                      <span className="portal-name">
                        <span className={`dot ${item.enabled ? 'on' : ''}`} />
                        {item.display_name || item.name}
                      </span>
                      <span className="api-path">{item.method} {item.path}</span>
                    </span>
                    <span className="api-meta">
                      <span className="purpose-badge">{item.purpose || '自定义'}</span>
                    </span>
                  </button>
                ))}
              </div>
            ) : (
              <p className="hint">还没有接口，点击「新增」创建一条。</p>
            )}
          </nav>
        </aside>

        <main className="content">
          <section className="card detail-head">
            <div className="breadcrumb">
              <button type="button" className="link-button" onClick={onBack}>配置清单</button>
              <span>/</span>
              <strong>{portal?.display_name || portalName}</strong>
            </div>
            <h2>{portal?.display_name || portalName}</h2>
            <p className="instance-name">实例名：<code>{portalName}</code></p>
            {portal && (
              <dl>
                <dt>分类</dt><dd>{portal.category || '—'}</dd>
                <dt>处理方式</dt><dd>{portal.kind}</dd>
                <dt>来源</dt><dd>{sourceLabel(portal.source)}</dd>
                <dt>状态</dt><dd>{portal.enabled ? '启用' : '停用'}</dd>
                <dt>验真基址</dt><dd>{portal.base_url || '—'}</dd>
                <dt>验真路径</dt><dd>{portal.introspect_path || '—'}</dd>
              </dl>
            )}
          </section>

          {!draft ? (
            <section className="card empty">
              <h2>还没有选中接口</h2>
              <p className="hint">点击左侧「新增」创建一条接口，或选择已有接口编辑与调试。</p>
            </section>
          ) : (
            <>
              <section className="card">
                <div className="card-heading">
                  <h2>{draftOriginalName ? `接口配置：${draftOriginalName}` : '新增接口'}</h2>
                  <span className="hint">接口标识是同一实例内的唯一键，可修改；改名后地址栏会同步更新</span>
                </div>
                <div className="form-grid">
                  <label>接口标识
                    <input
                      value={draft.name}
                      onChange={(event) => updateDraft('name', event.target.value)}
                      placeholder="introspect / identity / org"
                    />
                  </label>
                  <label>显示名
                    <input value={draft.display_name} onChange={(event) => updateDraft('display_name', event.target.value)} placeholder="令牌验真" />
                  </label>
                  <label>用途
                    <input value={draft.purpose} onChange={(event) => updateDraft('purpose', event.target.value)} placeholder="验真 / 身份 / 组织" />
                  </label>
                  <label>请求方法
                    <select value={draft.method} onChange={(event) => updateDraft('method', event.target.value)}>
                      {['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD'].map((method) => (
                        <option key={method} value={method}>{method}</option>
                      ))}
                    </select>
                  </label>
                  <label>排序值
                    <input value={draft.sort_order} onChange={(event) => updateDraft('sort_order', event.target.value)} />
                  </label>
                  <label className="wide-field">接口路径
                    <input value={draft.path} onChange={(event) => updateDraft('path', event.target.value)} placeholder="/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}" />
                  </label>
                  <label className="wide-field">请求头（JSON 对象，值支持 {`{token}`} 等占位符）
                    <textarea rows={2} value={draft.headers_json} onChange={(event) => updateDraft('headers_json', event.target.value)} />
                  </label>
                  <label className="wide-field">请求体模板
                    <textarea rows={2} value={draft.body_template} onChange={(event) => updateDraft('body_template', event.target.value)} />
                  </label>
                  <label className="wide-field">说明
                    <textarea rows={2} value={draft.description} onChange={(event) => updateDraft('description', event.target.value)} />
                  </label>
                  <label className="checkbox-field">
                    <input
                      type="checkbox"
                      checked={draft.enabled}
                      onChange={(event) => updateDraft('enabled', event.target.checked)}
                    />
                    启用该接口
                  </label>
                </div>
                <div className="actions">
                  <button type="button" className="primary" disabled={saving} onClick={() => void saveDraft()}>
                    {saving ? '保存中…' : '保存接口'}
                  </button>
                  <button type="button" onClick={cancelDraft}>取消</button>
                  {draftOriginalName && (
                    <button type="button" onClick={() => void deleteSelected()}>删除接口</button>
                  )}
                </div>
              </section>

              <section className="card">
                <h2>请求预览</h2>
                <p className="hint">真正请求由 WhoToken 后端发出；JWT 已打码，不会展示明文。</p>
                <pre className="request-preview">{preview}</pre>
              </section>

              <section className="card">
                <h2>调试</h2>
                <label>
                  JWT / jeecgtoken
                  <textarea
                    rows={3}
                    value={token}
                    onChange={(event) => setToken(event.target.value)}
                    placeholder="粘贴当前实例带出的令牌（JWT）"
                  />
                </label>
                <div className="actions">
                  <button type="button" className="primary" disabled={Boolean(busy)} onClick={() => void runIntrospect()}>
                    {busy === 'introspect' ? '解析中…' : '解析令牌'}
                  </button>
                  <button type="button" disabled={Boolean(busy) || !draftOriginalName} onClick={() => void runDebug()}>
                    {busy === 'debug' ? '调用中…' : '调用所选接口'}
                  </button>
                  <button type="button" onClick={() => { setToken(''); setIdentity(null); setDebugResult(null); setError(''); }}>清空</button>
                </div>
                <p className="hint">「解析令牌」按实例验真配置返回归一身份；「调用所选接口」返回所选外部接口的原始响应。</p>
                {error && <p className="error">{error}</p>}
              </section>

              {(identity || debugResult) && (
                <section className="card">
                  <h2>解析结果</h2>
                  {identity && (
                    <>
                      <p>
                        <span className={`badge ${identity.valid ? 'ok' : 'bad'}`}>
                          {identity.valid ? '令牌有效' : '令牌无效'}
                        </span>
                        {identity.valid
                          ? [identity.username, identity.realname].filter(Boolean).join(' / ')
                          : identity.reason || '门户判定无效'}
                      </p>
                      {identity.valid && (
                        <dl>
                          <dt>组织编码</dt><dd>{identity.org_code || '—'}</dd>
                          <dt>组织名称</dt><dd>{identity.org_name || '—'}</dd>
                          <dt>部门</dt><dd>{identity.depart_ids || '—'}</dd>
                          <dt>角色</dt><dd>{(identity.roles || []).join('、') || '—'}</dd>
                        </dl>
                      )}
                      <pre>{JSON.stringify(identity, null, 2)}</pre>
                    </>
                  )}
                  {debugResult && (
                    <>
                      <p>
                        <span className={`badge ${debugResult.status >= 200 && debugResult.status < 300 ? 'ok' : 'bad'}`}>
                          HTTP {debugResult.status}
                        </span>
                        耗时 {debugResult.elapsed_ms}ms
                        {debugResult.truncated && ' · 响应已截断'}
                      </p>
                      <pre>{debugResult.request_preview}</pre>
                      <pre>{debugResult.body || '（空响应）'}</pre>
                    </>
                  )}
                </section>
              )}

              {flow && (
                <details className="card flow-card">
                  <summary>查看 {flow.label} 的处理流程</summary>
                  <p className="hint">{flow.intro}</p>
                  <ol className="flow-list">
                    {flow.steps.map((step, index) => (
                      <li key={step.title}>
                        <strong>{index + 1}. {step.title}</strong>
                        <p>{step.detail}</p>
                      </li>
                    ))}
                  </ol>
                </details>
              )}
            </>
          )}
        </main>
      </div>
    </div>
  );
}
