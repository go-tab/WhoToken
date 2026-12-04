import { useCallback, useEffect, useState } from 'react';
import { api } from './api';
import type { Identity, PortalView } from './types';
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
        detail: '从 GET /v1/portals 拿到 base_url 与 introspect_path；地址来自后端配置，不在浏览器写死。',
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
  intro: '当前 kind 还没有专属流程说明，页面按服务端插件的默认行为展示。',
  steps: [
    {
      title: '读取平台配置',
      detail: '平台清单来自 GET /v1/portals；具体请求方式由服务端对应插件决定。',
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

function App() {
  const [serviceToken, setServiceToken] = useState('');
  const [portals, setPortals] = useState<PortalView[]>([]);
  const [selectedName, setSelectedName] = useState('');
  const [tokens, setTokens] = useState<Record<string, string>>({});
  const [results, setResults] = useState<Record<string, Identity | null>>({});
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [status, setStatus] = useState('尚未载入门户');
  const [globalError, setGlobalError] = useState('');
  const [loadingName, setLoadingName] = useState('');
  const [pendingToken, setPendingToken] = useState('');

  useEffect(() => {
    const fromUrl = new URLSearchParams(window.location.search).get('jeecgtoken');
    if (fromUrl) {
      setPendingToken(fromUrl);
      const url = new URL(window.location.href);
      url.searchParams.delete('jeecgtoken');
      window.history.replaceState(null, '', `${url.pathname}${url.search}${url.hash}`);
    }
  }, []);

  const selected = portals.find((item) => item.name === selectedName);
  const flow = selected ? flowFor(selected) : null;
  const token = selected ? tokens[selected.name] || '' : '';
  const identity = selected ? results[selected.name] || null : null;
  const error = selected ? errors[selected.name] || '' : '';
  const loading = Boolean(selected && loadingName === selected.name);

  const loadPortals = useCallback(async () => {
    setStatus('载入中…');
    setGlobalError('');
    try {
      const data = await api<PortalsData>('/v1/portals', serviceToken);
      setPortals(data.portals);
      const preferred = data.portals.find((item) => item.name === 'jeecgboot')?.name || data.portals[0]?.name || '';
      setSelectedName(preferred);
      if (pendingToken && preferred) {
        setTokens((prev) => ({ ...prev, [preferred]: pendingToken }));
        setPendingToken('');
      }
      setStatus(data.portals.length ? `已载入 ${data.portals.length} 个平台` : '没有启用的平台');
    } catch (err) {
      setStatus('载入失败');
      setGlobalError(err instanceof Error ? err.message : String(err));
    }
  }, [serviceToken, pendingToken]);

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
      const data = await api<Identity>('/v1/introspect', serviceToken, {
        portal: selected.name,
        jeecgtoken: token.trim(),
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
  }, [selected, serviceToken, token]);

  const clearToken = () => {
    if (!selected) return;
    setTokens((prev) => ({ ...prev, [selected.name]: '' }));
    setResults((prev) => ({ ...prev, [selected.name]: null }));
    setErrors((prev) => ({ ...prev, [selected.name]: '' }));
  };

  return (
    <div className="app">
      <header>
        <h1>WhoToken 调试台</h1>
        <p>一个平台一个菜单；服务地址来自后台配置，令牌只在本次请求中使用。</p>
      </header>
      <div className="layout">
        <aside className="sidebar">
          <section className="side-card">
            <h2>连接服务</h2>
            <label>
              服务 Bearer Token
              <input
                type="password"
                value={serviceToken}
                onChange={(event) => setServiceToken(event.target.value)}
                placeholder="WHOTOKEN_TOKEN"
              />
            </label>
            <button type="button" onClick={() => void loadPortals()}>载入门户配置</button>
            <p className="hint">{status}</p>
            {globalError && <p className="error">{globalError}</p>}
          </section>
          <nav className="portal-nav">
            <h2>平台</h2>
            {portals.length ? (
              <div className="portal-list">
                {portals.map((portal) => (
                  <button
                    key={portal.name}
                    type="button"
                    className={`portal-item ${portal.name === selectedName ? 'active' : ''}`}
                    onClick={() => setSelectedName(portal.name)}
                  >
                    <span className="portal-name">{portal.name}</span>
                    <span className="portal-kind">{portal.kind}</span>
                  </button>
                ))}
              </div>
            ) : (
              <p className="hint">尚未载入。若后台配置没有 enabled:true 的平台，请先启用并重启后端。</p>
            )}
          </nav>
        </aside>

        <main className="content">
          {!selected || !flow ? (
            <section className="card empty">
              <h2>选择一个平台</h2>
              <p className="hint">先在左侧输入服务 token 并载入门户配置，然后选择一个平台查看地址、流程和验真结果。</p>
            </section>
          ) : (
            <>
              <section className="card">
                <h2>{selected.name} · 服务地址</h2>
                <p className="hint">来源：GET /v1/portals（后端配置）。这里只展示，浏览器不直接修改后台配置。</p>
                <dl>
                  <dt>平台名</dt><dd>{selected.name}</dd>
                  <dt>类型</dt><dd>{selected.kind}</dd>
                  <dt>验真基址</dt><dd>{selected.base_url || '—'}</dd>
                  <dt>验真路径</dt><dd>{selected.introspect_path || '—'}</dd>
                  <dt>thirdType</dt><dd>{selected.third_type || '（默认）'}</dd>
                  <dt>tenantId</dt><dd>{selected.tenant_id || '（默认）'}</dd>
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
                <p className="hint">支持从地址栏 <code>?jeecgtoken=...</code> 自动填入首个或 jeecgboot 平台。</p>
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
