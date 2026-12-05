import { useCallback, useEffect, useState } from 'react';
import { api } from './api';
import type { ConfigSource, Identity, PortalDraft, PortalView } from './types';
import './styles.css';

interface PortalsData { portals: PortalView[] }

interface FlowStep {
  title: string;
  detail: string;
}

interface PortalFlow {
  label: string;
  intro: string;
  steps: FlowStep[];
  requestPreview: (portal: PortalView) => string;
}

function joinUrl(base: string, path: string): string {
  return `${base.replace(/\/+$/, '')}/${path.replace(/^\/+/, '')}`;
}

function sourceLabel(source: ConfigSource): string {
  return source === 'yaml' ? '默认' : '自定义';
}

function sourceDescription(source: ConfigSource): string {
  return source === 'yaml' ? '默认配置，只读' : '自定义配置，可编辑';
}

function jeecgPath(portal: PortalView): string {
  const template = portal.introspect_path || '/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}';
  return template
    .replace(/\{token\}/g, '<JWT>')
    .replace(/\{thirdType\}/g, portal.third_type || 'dataportal')
    .replace(/\{tenantId\}/g, portal.tenant_id || '0');
}

const FLOWS: Record<string, PortalFlow> = {
  jeecg: {
    label: 'JeecgBoot 令牌验真',
    intro: 'JeecgBoot 把登录态放在 JWT 里；WhoToken 把 JWT 放进门户验真路径，让门户自己判定这个令牌是谁。',
    steps: [
      {
        title: '读取服务地址',
        detail: '从配置清单拿到服务地址与验真路径；默认配置只读，自定义配置可编辑。',
      },
      {
        title: '填充路径占位符',
        detail: '用 URL 转义后的 token、thirdType、tenantId 替换 {token}、{thirdType}、{tenantId}。',
      },
      {
        title: '后端发起 GET',
        detail: 'WhoToken 后端带超时请求 JeecgBoot；令牌只用于本次请求，不写入日志。',
      },
      {
        title: '解析响应并归一',
        detail: 'success/code 决定令牌是否有效，userInfo 映射为 username、realname、orgCode、departIds、roles。',
      },
    ],
    requestPreview: (portal) => `GET ${joinUrl(portal.base_url, jeecgPath(portal))}`,
  },
  ruoyi: {
    label: 'RuoYi Bearer 验真',
    intro: 'RuoYi 的令牌不进 URL，而是放在 Authorization 请求头里调用 /getInfo。',
    steps: [
      {
        title: '读取服务地址',
        detail: '从 base_url 拼接验真路径；RuoYi 默认路径是 /getInfo。',
      },
      {
        title: '设置 Bearer 头',
        detail: '把门户令牌放进 Authorization: Bearer <JWT>，不拼到 URL 里。',
      },
      {
        title: '后端发起 GET',
        detail: 'WhoToken 后端带超时请求 RuoYi；令牌不会出现在页面地址或日志里。',
      },
      {
        title: '解析响应并归一',
        detail: 'code 决定有效性，user.userName、nickName、dept、roles 映射为统一身份字段。',
      },
    ],
    requestPreview: (portal) =>
      `GET ${joinUrl(portal.base_url, portal.introspect_path || '/getInfo')}\nAuthorization: Bearer <JWT>`,
  },
};

const FALLBACK_FLOW: PortalFlow = {
  label: '通用验真',
  intro: '当前处理方式还没有专属流程说明，页面按服务端插件的默认行为展示。',
  steps: [
    {
      title: '读取平台配置',
      detail: '平台清单来自配置清单；具体请求方式由服务端对应插件决定。',
    },
    {
      title: '提交令牌',
      detail: '令牌通过 POST /v1/introspect 交给 WhoToken 后端，不在浏览器直接请求门户。',
    },
    {
      title: '查看结果',
      detail: '后端返回归一身份；valid=false 时 reason 说明门户为什么拒绝。',
    },
  ],
  requestPreview: (portal) => `POST /v1/introspect\n{ "portal": "${portal.name}", "token": "<JWT>" }`,
};

function flowFor(portal: PortalView): PortalFlow {
  return FLOWS[portal.kind] || FALLBACK_FLOW;
}

function emptyDraft(): PortalDraft {
  return {
    name: '',
    display_name: '',
    category: 'jeecgboot',
    kind: 'jeecg',
    base_url: '',
    introspect_path: '/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}',
    third_type: '',
    tenant_id: '',
    timeout_ms: '5000',
    enabled: true,
    extra_json: '{}',
  };
}

function draftFromPortal(portal: PortalView): PortalDraft {
  return {
    name: portal.name,
    display_name: portal.display_name,
    category: portal.category,
    kind: portal.kind,
    base_url: portal.base_url,
    introspect_path: portal.introspect_path,
    third_type: portal.third_type,
    tenant_id: portal.tenant_id,
    timeout_ms: String(portal.timeout_ms),
    enabled: portal.enabled,
    extra_json: portal.extra_json,
  };
}

function App() {
  const [portals, setPortals] = useState<PortalView[]>([]);
  const [selectedName, setSelectedName] = useState('');
  const [tokens, setTokens] = useState<Record<string, string>>({});
  const [results, setResults] = useState<Record<string, Identity | null>>({});
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [status, setStatus] = useState('尚未载入门户');
  const [globalError, setGlobalError] = useState('');
  const [loadingName, setLoadingName] = useState('');
  const [pendingToken, setPendingToken] = useState('');
  const [draft, setDraft] = useState<PortalDraft | null>(null);
  const [draftOriginalName, setDraftOriginalName] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    const fromUrl = new URLSearchParams(window.location.search).get('jeecgtoken');
    if (fromUrl) {
      setPendingToken(fromUrl);
      const url = new URL(window.location.href);
      url.searchParams.delete('jeecgtoken');
      window.history.replaceState(null, '', `${url.pathname}${url.search}${url.hash}`);
    }
  }, []);

  const loadPortals = useCallback(async () => {
    setStatus('载入中…');
    setGlobalError('');
    try {
      const data = await api<PortalsData>('/v1/portals');
      setPortals(data.portals);
      const preferred =
        data.portals.find((item) => item.category === 'jeecgboot' && item.enabled)?.name ||
        data.portals[0]?.name ||
        '';
      setSelectedName(preferred);
      setStatus(data.portals.length ? `已载入 ${data.portals.length} 个平台实例` : '没有平台实例');
    } catch (err) {
      setStatus('载入失败');
      setGlobalError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useEffect(() => {
    void loadPortals();
  }, [loadPortals]);

  useEffect(() => {
    if (!portals.length || !pendingToken) return;
    const target =
      portals.find((item) => item.category === 'jeecgboot' && item.enabled)?.name ||
      portals[0].name;
    setSelectedName(target);
    setTokens((prev) => ({ ...prev, [target]: pendingToken }));
    setPendingToken('');
  }, [portals, pendingToken]);

  const selected = portals.find((item) => item.name === selectedName);
  const flow = selected ? flowFor(selected) : null;
  const token = selected ? tokens[selected.name] || '' : '';
  const identity = selected ? results[selected.name] || null : null;
  const error = selected ? errors[selected.name] || '' : '';
  const loading = Boolean(selected && loadingName === selected.name);
  const categories = Array.from(new Set(portals.map((item) => item.category || item.kind))).sort();

  const introspect = useCallback(async () => {
    if (!selected) return;
    if (!token.trim()) {
      setErrors((prev) => ({ ...prev, [selected.name]: '请填写当前平台的令牌。' }));
      return;
    }
    setLoadingName(selected.name);
    setErrors((prev) => ({ ...prev, [selected.name]: '' }));
    setResults((prev) => ({ ...prev, [selected.name]: null }));
    try {
      const data = await api<Identity>('/v1/introspect', {
        method: 'POST',
        body: { portal: selected.name, jeecgtoken: token.trim() },
      });
      setResults((prev) => ({ ...prev, [selected.name]: data }));
    } catch (err) {
      setErrors((prev) => ({
        ...prev,
        [selected.name]: err instanceof Error ? err.message : String(err),
      }));
    } finally {
      setLoadingName('');
    }
  }, [selected, token]);

  const clearToken = () => {
    if (!selected) return;
    setTokens((prev) => ({ ...prev, [selected.name]: '' }));
    setResults((prev) => ({ ...prev, [selected.name]: null }));
    setErrors((prev) => ({ ...prev, [selected.name]: '' }));
  };

  const updateDraft = (field: keyof PortalDraft, value: string | boolean) => {
    setDraft((prev) => (prev ? { ...prev, [field]: value } : prev));
  };

  const openCreate = () => {
    setDraft(emptyDraft());
    setDraftOriginalName('');
  };

  const openEdit = (portal: PortalView) => {
    setDraft(draftFromPortal(portal));
    setDraftOriginalName(portal.name);
  };

  const saveDraft = async () => {
    if (!draft) return;
    setSaving(true);
    setGlobalError('');
    try {
      const body = { ...draft, timeout_ms: Number(draft.timeout_ms) || 5000 };
      if (draftOriginalName) {
        await api<PortalView>(`/v1/portals/${encodeURIComponent(draftOriginalName)}`, {
          method: 'PUT',
          body,
        });
      } else {
        await api<PortalView>('/v1/portals', { method: 'POST', body });
      }
      setDraft(null);
      setDraftOriginalName('');
      await loadPortals();
      setSelectedName(body.name);
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const deleteByName = async (name: string) => {
    if (!window.confirm(`删除配置「${name}」？默认配置不受影响。`)) return;
    setGlobalError('');
    try {
      await api(`/v1/portals/${encodeURIComponent(name)}`, { method: 'DELETE' });
      await loadPortals();
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : String(err));
    }
  };

  return (
    <div className="app">
      <header>
        <h1>WhoToken 调试台</h1>
        <p>按实例名区分接线，按分类管理；默认配置只读，自定义配置可编辑。</p>
      </header>
      <div className="layout">
        <aside className="sidebar">
          <section className="side-card">
            <div className="toolbar">
              <button type="button" onClick={() => void loadPortals()}>重新载入</button>
              <button type="button" className="primary" onClick={openCreate}>新增</button>
            </div>
            <p className="hint">{status}</p>
            {globalError && <p className="error">{globalError}</p>}
          </section>
          <nav className="portal-nav">
            <h2>平台实例</h2>
            {portals.length ? (
              <div className="portal-groups">
                {categories.map((category) => (
                  <div key={category} className="portal-group">
                    <div className="group-label">
                      <span className="category-badge">{category}</span>
                      <span className="hint">{portals.filter((item) => item.category === category).length} 个实例</span>
                    </div>
                    {portals
                      .filter((item) => item.category === category)
                      .map((portal) => (
                        <button
                          key={portal.name}
                          type="button"
                          className={`portal-item ${portal.name === selectedName ? 'active' : ''}`}
                          onClick={() => setSelectedName(portal.name)}
                        >
                          <span className="portal-main">
                            <span className="portal-name">
                              <span className={`dot ${portal.enabled ? 'on' : ''}`} />
                              {portal.name}
                            </span>
                            <span className="portal-display">{portal.display_name || '未命名实例'}</span>
                          </span>
                          <span className="portal-meta">
                            <span className="portal-kind">{portal.kind}</span>
                            <span className={`source-badge ${portal.source}`}>{sourceLabel(portal.source)}</span>
                          </span>
                        </button>
                      ))}
                  </div>
                ))}
              </div>
            ) : (
              <p className="hint">没有配置。可点击「新增」创建一条。</p>
            )}
          </nav>
        </aside>

        <main className="content">
          <section className="card list-card">
            <div className="card-heading">
              <h2>配置清单</h2>
              <span className="hint">同名配置只显示一条；自定义配置优先于默认配置</span>
            </div>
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
                    {portals.map((portal) => (
                      <tr key={portal.name} className={portal.name === selectedName ? 'active-row' : ''}>
                        <td>
                          <button type="button" className="link-button" onClick={() => setSelectedName(portal.name)}>
                            {portal.name}
                          </button>
                          <div className="subtext">{portal.display_name || '—'}</div>
                        </td>
                        <td><span className="category-badge">{portal.category || '—'}</span></td>
                        <td><span className="portal-kind">{portal.kind}</span></td>
                        <td><span className={`source-badge ${portal.source}`}>{sourceLabel(portal.source)}</span></td>
                        <td>
                          <span className={`dot ${portal.enabled ? 'on' : ''}`} />
                          {portal.enabled ? '启用' : '停用'}
                        </td>
                        <td className="address" title={portal.base_url}>{portal.base_url || '—'}</td>
                        <td>
                          <div className="row-actions">
                            <button type="button" onClick={() => setSelectedName(portal.name)}>查看</button>
                            {portal.source === 'sqlite' && (
                              <>
                                <button type="button" onClick={() => openEdit(portal)}>编辑</button>
                                <button type="button" onClick={() => void deleteByName(portal.name)}>删除</button>
                              </>
                            )}
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <p className="hint">暂无配置。</p>
            )}
          </section>

          {draft && (
            <section className="card">
              <h2>{draftOriginalName ? `编辑配置：${draftOriginalName}` : '新增配置'}</h2>
              <p className="hint">实例名建议写成「平台族 + 版本 + 特殊配置」，例如 jeecg-3.8.3-dataportal；分类标签用于页面分组。</p>
              <div className="form-grid">
                <label>实例名
                  <input
                    value={draft.name}
                    disabled={Boolean(draftOriginalName)}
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
                <label>thirdType
                  <input value={draft.third_type} onChange={(event) => updateDraft('third_type', event.target.value)} />
                </label>
                <label>tenantId
                  <input value={draft.tenant_id} onChange={(event) => updateDraft('tenant_id', event.target.value)} />
                </label>
                <label className="wide-field">扩展字段 extra_json
                  <textarea rows={3} value={draft.extra_json} onChange={(event) => updateDraft('extra_json', event.target.value)} />
                </label>
                <label className="checkbox-field">
                  <input
                    type="checkbox"
                    checked={draft.enabled}
                    onChange={(event) => updateDraft('enabled', event.target.checked)}
                  />
                  启用该配置
                </label>
              </div>
              <div className="actions">
                <button type="button" className="primary" disabled={saving} onClick={() => void saveDraft()}>
                  {saving ? '保存中…' : '保存配置'}
                </button>
                <button type="button" onClick={() => { setDraft(null); setDraftOriginalName(''); }}>取消</button>
              </div>
            </section>
          )}

          {!selected || !flow ? (
            <section className="card empty">
              <h2>选择一个平台实例</h2>
              <p className="hint">在左侧或配置清单里选择一个实例查看地址、流程和验真结果，也可以点击「新增」。</p>
            </section>
          ) : (
            <>
              <section className="card">
                <div className="card-heading">
                  <div>
                    <h2>{selected.display_name || selected.name}</h2>
                    <p className="instance-name">实例名：<code>{selected.name}</code></p>
                  </div>
                  <div className="card-actions">
                    {selected.source === 'sqlite' ? (
                      <>
                        <button type="button" onClick={() => openEdit(selected)}>编辑</button>
                        <button type="button" onClick={() => void deleteByName(selected.name)}>删除</button>
                      </>
                    ) : (
                      <span className="hint">默认配置只读</span>
                    )}
                  </div>
                </div>
                <p className="hint">
                  分类：<span className="category-badge">{selected.category || '—'}</span>
                  来源：<span className={`source-badge ${selected.source}`}>{sourceLabel(selected.source)}</span>
                  {' · '}{sourceDescription(selected.source)}
                </p>
                <dl>
                  <dt>处理方式</dt><dd>{selected.kind}</dd>
                  <dt>状态</dt><dd>{selected.enabled ? '启用' : '停用'}</dd>
                  <dt>验真基址</dt><dd>{selected.base_url || '—'}</dd>
                  <dt>验真路径</dt><dd>{selected.introspect_path || '—'}</dd>
                  <dt>thirdType</dt><dd>{selected.third_type || '（默认）'}</dd>
                  <dt>tenantId</dt><dd>{selected.tenant_id || '（默认）'}</dd>
                  <dt>超时</dt><dd>{selected.timeout_ms}ms</dd>
                  <dt>扩展字段</dt><dd>{selected.extra_json}</dd>
                </dl>
              </section>

              <section className="card">
                <h2>请求预览</h2>
                <p className="hint">真正请求由 WhoToken 后端发出；JWT 已打码，不会展示明文。</p>
                <pre className="request-preview">{flow.requestPreview(selected)}</pre>
              </section>

              <section className="card">
                <h2>{flow.label} · 处理流程</h2>
                <p className="hint">{flow.intro}</p>
                <ol className="flow-list">
                  {flow.steps.map((step, index) => (
                    <li key={step.title}>
                      <strong>{index + 1}. {step.title}</strong>
                      <p>{step.detail}</p>
                    </li>
                  ))}
                </ol>
              </section>

              <section className="card">
                <h2>门户令牌</h2>
                <label>
                  JWT / jeecgtoken
                  <textarea
                    rows={4}
                    value={token}
                    onChange={(event) => setTokens((prev) => ({ ...prev, [selected.name]: event.target.value }))}
                    placeholder="粘贴当前平台带出的令牌（JWT）"
                  />
                </label>
                <div className="actions">
                  <button type="button" className="primary" disabled={loading} onClick={() => void introspect()}>
                    {loading ? '解析中…' : '解析令牌'}
                  </button>
                  <button type="button" onClick={clearToken}>清空</button>
                </div>
                <p className="hint">支持从地址栏 <code>?jeecgtoken=...</code> 自动填入首个启用的 jeecgboot 分类实例。</p>
                {error && <p className="error">{error}</p>}
              </section>

              <section className="card wide">
                <h2>解析结果</h2>
                {identity ? (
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
                ) : (
                  <p className="hint">填写令牌后点击「解析令牌」，这里显示归一身份。</p>
                )}
              </section>
            </>
          )}
        </main>
      </div>
    </div>
  );
}

export default App;
