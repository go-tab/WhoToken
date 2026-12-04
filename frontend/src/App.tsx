import { useCallback, useEffect, useState } from 'react';
import { api } from './api';
import type { Identity, PortalView } from './types';
import './styles.css';

interface PortalsData { portals: PortalView[] }

function App() {
  const [serviceToken, setServiceToken] = useState('');
  const [portals, setPortals] = useState<PortalView[]>([]);
  const [portal, setPortal] = useState('');
  const [token, setToken] = useState('');
  const [identity, setIdentity] = useState<Identity | null>(null);
  const [status, setStatus] = useState('尚未载入门户');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    const fromUrl = new URLSearchParams(window.location.search).get('jeecgtoken');
    if (fromUrl) {
      setToken(fromUrl);
      const url = new URL(window.location.href);
      url.searchParams.delete('jeecgtoken');
      window.history.replaceState(null, '', `${url.pathname}${url.search}${url.hash}`);
    }
  }, []);

  const selected = portals.find((item) => item.name === portal);

  const loadPortals = useCallback(async () => {
    setStatus('载入中…');
    setError('');
    try {
      const data = await api<PortalsData>('/v1/portals', serviceToken);
      setPortals(data.portals);
      setPortal(data.portals[0]?.name || '');
      setStatus(data.portals.length ? `已载入 ${data.portals.length} 个门户` : '没有启用的门户');
    } catch (err) {
      setStatus('载入失败');
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [serviceToken]);

  const introspect = useCallback(async () => {
    if (!portal) { setError('请先载入门户并选择一项。'); return; }
    if (!token.trim()) { setError('请填写门户令牌。'); return; }
    setLoading(true);
    setError('');
    setIdentity(null);
    try {
      const data = await api<Identity>('/v1/introspect', serviceToken, { portal, jeecgtoken: token.trim() });
      setIdentity(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [portal, serviceToken, token]);

  return (
    <div className="app">
      <header>
        <h1>WhoToken 调试台</h1>
        <p>门户令牌验真：地址由服务端配置，令牌仅用于本次请求，不写入日志。</p>
      </header>
      <main>
        <section className="card">
          <h2>1. 连接服务</h2>
          <label>服务 Bearer Token
            <input type="password" value={serviceToken} onChange={(e) => setServiceToken(e.target.value)} placeholder="WHOTOKEN_TOKEN" />
          </label>
          <button onClick={() => void loadPortals()}>载入门户配置</button>
          <p className="hint">{status}</p>
        </section>
        <section className="card">
          <h2>2. 门户与服务地址</h2>
          <label>门户
            <select value={portal} onChange={(e) => setPortal(e.target.value)}>
              {!portals.length && <option value="">（先载入门户）</option>}
              {portals.map((p) => <option key={p.name} value={p.name}>{p.name}（{p.kind}）</option>)}
            </select>
          </label>
          <dl>
            <dt>验真基址</dt><dd>{selected?.base_url || '—'}</dd>
            <dt>验真路径</dt><dd>{selected?.introspect_path || '—'}</dd>
            <dt>thirdType</dt><dd>{selected?.third_type || '（默认）'}</dd>
            <dt>tenantId</dt><dd>{selected?.tenant_id || '（默认）'}</dd>
          </dl>
        </section>
        <section className="card">
          <h2>3. 门户令牌</h2>
          <label>jeecgtoken / 门户 JWT
            <textarea rows={4} value={token} onChange={(e) => setToken(e.target.value)} placeholder="粘贴门户带出的令牌（JWT）" />
          </label>
          <div className="actions">
            <button className="primary" disabled={loading} onClick={() => void introspect()}>{loading ? '解析中…' : '解析令牌'}</button>
            <button onClick={() => { setToken(''); setIdentity(null); }}>清空</button>
          </div>
          <p className="hint">支持从地址栏 <code>?jeecgtoken=...</code> 自动填入。</p>
        </section>
        <section className="card wide">
          <h2>4. 解析结果</h2>
          {identity ? (
            <>
              <p><span className={`badge ${identity.valid ? 'ok' : 'bad'}`}>{identity.valid ? '令牌有效' : '令牌无效'}</span>
                {identity.valid ? [identity.username, identity.realname].filter(Boolean).join(' / ') : (identity.reason || '门户判定无效')}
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
          ) : <p className="hint">填写令牌后点击「解析令牌」，这里显示归一身份。</p>}
          {error && <p className="error">{error}</p>}
        </section>
      </main>
    </div>
  );
}

export default App;
