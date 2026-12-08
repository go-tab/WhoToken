import { useCallback, useEffect, useState } from 'react';
import { api } from './api';
import {
  composeLiveRequest, displayRequestValue, draftFromAPI, formatHeaders, identityText,
  prettyText, previewOf, readSelectedAPI, SCRIPT_CONTRACT, urlPair, writeSelectedAPI,
} from './portalShared';
import type { AggregateResult, APIRunResult, DebugTokenView, PortalAPI, PortalAPIsData, PortalSection, PortalView } from './types';

interface Props {
  portalName: string;
  onGoSection?: (section: PortalSection, query?: Record<string, string>) => void;
}

type DebugTab = 'sequence' | 'single' | 'preview' | 'contract';

const DEBUG_TABS: DebugTab[] = ['sequence', 'single', 'preview', 'contract'];
const DEBUG_TAB_KEY = 'tab';

const TAB_LABELS: [DebugTab, string][] = [
  ['sequence', '顺序调用'],
  ['single', '单接口调试'],
  ['preview', '请求预览'],
  ['contract', '接入约定'],
];

function readDebugTab(): DebugTab {
  const params = new URLSearchParams(window.location.search);
  const value = params.get(DEBUG_TAB_KEY) as DebugTab | null;
  if (value && DEBUG_TABS.includes(value)) return value;
  // 从接口配置页带 ?api= 跳过来时，直接落在单接口调试。
  return params.has('api') ? 'single' : 'sequence';
}

function writeDebugTab(tab: DebugTab): void {
  const url = new URL(window.location.href);
  url.searchParams.set(DEBUG_TAB_KEY, tab);
  const next = `${url.pathname}${url.search}${url.hash}`;
  const current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
  if (next !== current) window.history.replaceState(null, '', next);
}

interface TokenFieldProps {
  tokenParam: string;
  token: string;
  showToken: boolean;
  onToken: (value: string) => void;
  onShowToken: (value: boolean) => void;
  /** 已存令牌的失效时间戳（毫秒）；0 表示没存储 */
  savedExpiresAt: number;
  saving: boolean;
  onSaveToken: () => void;
  onClearStoredToken: () => void;
}

// 已存令牌的时效提示：门户令牌默认 7 天，令牌自身 exp 更早则按 exp。
function formatTokenDeadline(expiresAt: number): string {
  return new Date(expiresAt).toLocaleString('zh-CN', {
    month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
  });
}

function TokenField({
  tokenParam, token, showToken, onToken, onShowToken, savedExpiresAt, saving, onSaveToken, onClearStoredToken,
}: TokenFieldProps) {
  return (
    <>
      <label className="wide-field">令牌 JWT / {tokenParam}
        <textarea
          rows={3}
          value={token}
          onChange={(event) => onToken(event.target.value)}
          placeholder={`粘贴 A 带出的令牌（${tokenParam}）`}
        />
      </label>
      <div className="actions wide-field token-store">
        <button type="button" onClick={onSaveToken} disabled={saving || !token.trim()}>
          {saving ? '保存中…' : '保存令牌'}
        </button>
        <button type="button" onClick={onClearStoredToken} disabled={saving || !savedExpiresAt}>
          清除已存令牌
        </button>
        <span className="hint">
          {savedExpiresAt
            ? `已存到本地库，有效至 ${formatTokenDeadline(savedExpiresAt)}（令牌 exp 更早则按 exp）`
            : '未存储：关闭页面后需要重新粘贴'}
        </span>
      </div>
      <label className="checkbox-field wide-field token-reveal">
        <input type="checkbox" checked={showToken} onChange={(event) => onShowToken(event.target.checked)} />
        <span>在本机显示真实令牌（只影响本页显示；C 的日志与响应始终打码为 <code>&lt;JWT&gt;</code>）</span>
      </label>
    </>
  );
}

interface LiveRequestBlockProps {
  portal: PortalView | null;
  item: PortalAPI;
  token: string;
  showToken: boolean;
  detailed?: boolean;
}

// 按接口登记在本机拼出地址，令牌一变就跟着变，不用等请求发出才知道打到了哪里。
function LiveRequestBlock({ portal, item, token, showToken, detailed = false }: LiveRequestBlockProps) {
  const live = composeLiveRequest(portal, item, token, showToken);
  return (
    <div className="live-request">
      <div className="live-request-head">
        <span className="order-no">{item.sort_order}</span>
        <code>{item.name}</code>
        <span className="hint">{item.display_name || item.purpose || '—'}</span>
      </div>
      <pre className="request-preview live-url">{live.line}</pre>
      {detailed && (
        <pre className="request-preview live-detail">{live.detail || '（无自定义请求头 / 请求体）'}</pre>
      )}
      {live.error && <p className="error">{live.error}</p>}
    </div>
  );
}

type ResultTab = 'body' | 'responseHeaders' | 'requestInfo' | 'requestHeaders';

// 「返回内容」必须是第一个 tab；返回头、请求信息、请求头各占一个 tab。
const RESULT_TABS: [ResultTab, string][] = [
  ['body', '返回内容'],
  ['responseHeaders', '返回头'],
  ['requestInfo', '请求信息'],
  ['requestHeaders', '请求头'],
];

interface ResultTabsProps {
  result: APIRunResult;
  token: string;
  showToken: boolean;
}

// 单接口调试与顺序调用的每一条结果共用这套 tab，内容互不混在一起。
function ResultTabs({ result, token, showToken }: ResultTabsProps) {
  const [active, setActive] = useState<ResultTab>('body');
  const reveal = (text: string) => displayRequestValue(text, token, showToken);
  return (
    <div className="result-tabs">
      <div className="result-tab-bar script-tabs">
        {RESULT_TABS.map(([key, label]) => (
          <button
            key={key}
            type="button"
            className={`script-tab ${active === key ? 'active' : ''}`}
            onClick={() => setActive(key)}
          >
            {label}
          </button>
        ))}
      </div>
      <div className="result-tab-body">
        {active === 'body' && (
          <>
            <div className="result-block">
              <strong>output（结果脚本产出）</strong>
              <pre>{reveal(prettyText(result.output))}</pre>
            </div>
            <div className="result-block">
              <strong>原始响应 body</strong>
              <pre>{reveal(prettyText(result.body))}</pre>
            </div>
            {result.truncated && <p className="hint">响应已截断（上限 64 KiB）</p>}
          </>
        )}
        {active === 'responseHeaders' && (
          <pre className="request-preview">{reveal(formatHeaders(result.response_headers, '（上游没有返回响应头）'))}</pre>
        )}
        {active === 'requestInfo' && (
          <>
            <div className="result-block">
              <strong>请求方法 / 实际地址</strong>
              <pre className="request-preview">{reveal(`${result.request_method || '—'} ${result.request_url || '—'}`)}</pre>
            </div>
            <div className="result-block">
              <strong>请求体</strong>
              <pre>{reveal(result.request_body || '（无请求体）')}</pre>
            </div>
            <div className="result-block">
              <strong>状态 / 耗时</strong>
              <pre>{`HTTP ${result.status || 'ERR'} · ${result.elapsed_ms}ms`}</pre>
            </div>
            <div className="result-block">
              <strong>完整请求预览（服务端打码）</strong>
              <pre className="request-preview">{reveal(result.request_preview || '（请求未发出）')}</pre>
            </div>
          </>
        )}
        {active === 'requestHeaders' && (
          <pre className="request-preview">{reveal(formatHeaders(result.request_headers, '（这条接口没有配置请求头）'))}</pre>
        )}
      </div>
    </div>
  );
}

// 独立的「调试台」页：只放调用与结果，按内容分 tab，不再和配置表单堆在一起。
export default function PortalDebugPage({ portalName, onGoSection }: Props) {
  const [portal, setPortal] = useState<PortalView | null>(null);
  const [tokenParam, setTokenParam] = useState('jeecgtoken');
  const [apis, setApis] = useState<PortalAPI[]>([]);
  const [tab, setTab] = useState<DebugTab>(readDebugTab);
  const [selectedAPI, setSelectedAPI] = useState('');
  const [token, setToken] = useState('');
  /** 该实例已存令牌的失效时间；0 表示没存 */
  const [savedExpiresAt, setSavedExpiresAt] = useState(0);
  const [tokenSaving, setTokenSaving] = useState(false);
  const [showToken, setShowToken] = useState(true);
  const [status, setStatus] = useState('尚未载入接口');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [aggregateResult, setAggregateResult] = useState<AggregateResult | null>(null);
  const [debugResult, setDebugResult] = useState<APIRunResult | null>(null);
  // 结果里要还原的令牌按「发出那一次」锁定，之后改输入框不会把旧结果拼上新令牌。
  const [aggregateToken, setAggregateToken] = useState('');
  const [singleToken, setSingleToken] = useState('');

  const load = useCallback(async () => {
    setStatus('载入中…');
    setError('');
    try {
      const data = await api<PortalAPIsData>(`/whotoken/v1/portals/${encodeURIComponent(portalName)}/apis`);
      setPortal(data.portal);
      setTokenParam(data.token_param || 'jeecgtoken');
      setApis(data.apis);
      const wanted = readSelectedAPI();
      const chosen = data.apis.find((item) => item.name === wanted)
        || data.apis.find((item) => item.enabled)
        || data.apis[0];
      setSelectedAPI((prev) => (prev && data.apis.some((item) => item.name === prev)
        ? prev
        : chosen?.name || ''));
      const enabledCount = data.apis.filter((item) => item.enabled).length;
      setStatus(`共 ${data.apis.length} 条接口 · ${enabledCount} 条启用`);
      // 该实例存过的调试令牌直接回填，省得每次重贴；读不到就保持空
      try {
        const stored = await api<DebugTokenView>(`/whotoken/v1/portals/${encodeURIComponent(portalName)}/debug-token`);
        if (stored.saved && stored.token) {
          setToken(stored.token);
          setSavedExpiresAt(stored.expires_at || 0);
        } else {
          setSavedExpiresAt(0);
        }
      } catch {
        setSavedExpiresAt(0);
      }
    } catch (err) {
      setStatus('载入失败');
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [portalName]);

  useEffect(() => {
    void load();
  }, [load]);

  const switchTab = (next: DebugTab) => {
    setTab(next);
    writeDebugTab(next);
  };

  const changeSelectedAPI = (name: string) => {
    setSelectedAPI(name);
    writeSelectedAPI(name, true);
    setDebugResult(null);
  };

  const withToken = (): string | null => {
    const value = token.trim();
    if (!value) {
      setError('请填写当前实例带出的令牌。');
      return null;
    }
    setError('');
    return value;
  };

  const runAggregate = async () => {
    const value = withToken();
    if (!value) return;
    setBusy(true);
    setError('');
    setAggregateResult(null);
    setAggregateToken(value);
    try {
      const query = { portal: portalName, [tokenParam]: value };
      const search = new URLSearchParams(query).toString();
      const data = await api<AggregateResult>('/whotoken/v1/aggregate', {
        method: 'POST',
        body: {
          request: {
            method: 'GET',
            url: `${window.location.origin}/page?${search}`,
            path: '/page',
            query,
            headers: {},
            cookies: {},
          },
        },
      });
      setAggregateResult(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const runOne = async () => {
    if (!selectedAPI) return;
    const value = withToken();
    if (!value) return;
    setBusy(true);
    setError('');
    setDebugResult(null);
    setSingleToken(value);
    try {
      const data = await api<APIRunResult>(
        `/whotoken/v1/portals/${encodeURIComponent(portalName)}/apis/${encodeURIComponent(selectedAPI)}/debug`,
        { method: 'POST', body: { token: value } },
      );
      setDebugResult(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  // 保存到本地库：默认 7 天（令牌 exp 更早则按 exp），换页面/重启进程后仍能回填。
  const saveStoredToken = async () => {
    const value = token.trim();
    if (!value) {
      setError('请先粘贴令牌再保存。');
      return;
    }
    setTokenSaving(true);
    setError('');
    try {
      const saved = await api<DebugTokenView>(
        `/whotoken/v1/portals/${encodeURIComponent(portalName)}/debug-token`,
        { method: 'PUT', body: { token: value, token_param: tokenParam } },
      );
      setSavedExpiresAt(saved.saved ? saved.expires_at || 0 : 0);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setTokenSaving(false);
    }
  };

  const clearStoredToken = async () => {
    setTokenSaving(true);
    setError('');
    try {
      await api<DebugTokenView>(
        `/whotoken/v1/portals/${encodeURIComponent(portalName)}/debug-token`,
        { method: 'PUT', body: { token: '' } },
      );
      setSavedExpiresAt(0);
      setToken('');
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setTokenSaving(false);
    }
  };

  const clearAll = () => {
    setToken('');
    setAggregateResult(null);
    setDebugResult(null);
    setAggregateToken('');
    setSingleToken('');
    setError('');
  };

  const exampleURL = `https://<B 的页面地址>?portal=${encodeURIComponent(portalName)}&${encodeURIComponent(tokenParam)}=<JWT>`;
  const enabledAPIs = apis.filter((item) => item.enabled);
  const selected = apis.find((item) => item.name === selectedAPI);
  const preview = selected ? previewOf(portal, draftFromAPI(selected)) : '选择一个接口后显示请求预览。';
  const urls = selected ? urlPair(portal, draftFromAPI(selected)) : null;

  return (
    <div className="app">
      <header>
        <h1>调试台 · {portal?.display_name || portalName}</h1>
        <p>这一页只放调用与结果，按内容分成四个 tab。实例字段在「实例配置」页，接口登记在「接口配置」页。</p>
      </header>

      <section className="card">
        <div className="portal-debug-tabs script-tabs">
          {TAB_LABELS.map(([key, label]) => (
            <button
              key={key}
              type="button"
              className={`script-tab ${tab === key ? 'active' : ''}`}
              onClick={() => switchTab(key)}
            >
              {label}
            </button>
          ))}
        </div>
        <p className="hint">{status} · 当前 tab：<strong>{TAB_LABELS.find(([key]) => key === tab)?.[1]}</strong> · 令牌参数 <code>{tokenParam}</code></p>
        {error && <p className="error">{error}</p>}
      </section>

      {tab === 'sequence' && (
        <>
          <section className="card call-panel">
            <div className="card-heading">
              <div>
                <h2>按接口顺序跑一遍</h2>
                <p className="hint">填令牌即可，C 会把这个实例的 {enabledAPIs.length} 条启用接口逐个请求一遍，返回完整结果列表。</p>
              </div>
              <span className="badge ok">使用方入口</span>
            </div>
            <div className="form-grid">
              <TokenField
                tokenParam={tokenParam}
                token={token}
                showToken={showToken}
                onToken={setToken}
                onShowToken={setShowToken}
                savedExpiresAt={savedExpiresAt}
                saving={tokenSaving}
                onSaveToken={() => void saveStoredToken()}
                onClearStoredToken={() => void clearStoredToken()}
              />
            </div>
            <div className="actions">
              <button type="button" className="primary" disabled={busy} onClick={() => void runAggregate()}>
                {busy ? '请求中…' : '获取全部信息'}
              </button>
              <button type="button" onClick={clearAll}>清空</button>
            </div>
            <div className="live-requests">
              <h3>本次会请求的真实地址（随令牌实时变化）</h3>
              <p className="hint">下面按接口登记拼出 {enabledAPIs.length} 条启用接口的地址；填入什么就显示什么，不用等请求发出才知道打到了哪里。</p>
              {enabledAPIs.length
                ? enabledAPIs.map((item) => (
                  <LiveRequestBlock key={item.name} portal={portal} item={item} token={token} showToken={showToken} detailed />
                ))
                : <p className="hint">没有启用的接口。</p>}
              <p className="hint">若请求脚本改写了 method / path / headers / body，以返回结果的「请求信息」「请求头」两个 tab 为准。</p>
            </div>
            <p className="hint">C 建议 B 从地址栏清理：{aggregateResult?.strip_query.join('、') || `portal、${tokenParam}`}。</p>
          </section>

          {aggregateResult && (
            <section className="card result-panel">
              <div className="card-heading">
                <h2>返回给 B 的结果</h2>
                <span className={`badge ${aggregateResult.identity.valid ? 'ok' : 'bad'}`}>
                  {aggregateResult.identity.valid ? '有效' : '无效'}
                </span>
              </div>
              <p className="hint">
                实例：{aggregateResult.portal?.name || '未命中'} · 令牌来源：{aggregateResult.token_source || '未命中'} ·
                接口结果：{aggregateResult.apis.length} 条 · 建议清理：{aggregateResult.strip_query.join('、') || '—'}
              </p>
              {!aggregateResult.identity.valid && aggregateResult.identity.reason && (
                <p className="error">原因：{identityText(aggregateResult.identity.reason)}</p>
              )}
              <h3>页面变量池 identity</h3>
              <p className="hint">各接口结果脚本加工出的字段按接口顺序汇总，先到先得；B 可直接放进页面变量池。</p>
              <pre className="request-preview">{JSON.stringify(aggregateResult.identity, null, 2)}</pre>
              <h3>接口结果列表 apis（顺序一致）</h3>
              {aggregateResult.apis.length ? (
                <div className="api-results">
                  {aggregateResult.apis.map((item, index) => (
                    <details
                      className="api-result"
                      key={`${item.name}-${index}`}
                      open={item.error !== '' || index === 0}
                    >
                      <summary>
                        <span className="order-no">{index + 1}</span>
                        <span>{item.display_name || item.name}</span>
                        <code>{item.name}</code>
                        <span className={`badge ${item.status >= 200 && item.status < 300 && !item.error ? 'ok' : 'bad'}`}>
                          {item.status || 'ERR'}
                        </span>
                        <span className="hint">{item.elapsed_ms}ms</span>
                      </summary>
                      <div className="api-result-body">
                        <p className="target-row">
                          {item.targets.length
                            ? item.targets.map((target) => <span key={target} className="target-badge">{target}</span>)
                            : <span className="hint">未标注 targets</span>}
                        </p>
                        {item.error && <p className="error">{item.error}</p>}
                        <ResultTabs result={item} token={aggregateToken} showToken={showToken} />
                      </div>
                    </details>
                  ))}
                </div>
              ) : (
                <p className="hint">未命中实例或令牌，没有执行任何接口。</p>
              )}
            </section>
          )}
        </>
      )}

      {tab === 'single' && (
        <>
          <section className="card call-panel">
            <div className="card-heading">
              <div>
                <h2>单接口调试</h2>
                <p className="hint">只跑选中的一条接口，同样走「请求脚本 → HTTP → 结果脚本」两个环节。</p>
              </div>
              <span className="badge ok">逐条排查</span>
            </div>
            <div className="form-grid">
              <label className="wide-field">选择接口
                <select value={selectedAPI} onChange={(event) => changeSelectedAPI(event.target.value)}>
                  {apis.map((item) => (
                    <option key={item.name} value={item.name}>
                      {item.sort_order} · {item.display_name || item.name}（{item.name}）{item.enabled ? '' : ' · 已停用'}
                    </option>
                  ))}
                </select>
              </label>
              <TokenField
                tokenParam={tokenParam}
                token={token}
                showToken={showToken}
                onToken={setToken}
                onShowToken={setShowToken}
                savedExpiresAt={savedExpiresAt}
                saving={tokenSaving}
                onSaveToken={() => void saveStoredToken()}
                onClearStoredToken={() => void clearStoredToken()}
              />
            </div>
            <div className="actions">
              <button type="button" className="primary" disabled={busy || !selectedAPI} onClick={() => void runOne()}>
                {busy ? '请求中…' : '运行这条接口'}
              </button>
              <button type="button" onClick={clearAll}>清空</button>
              <button type="button" onClick={() => onGoSection?.('apis', { api: selectedAPI })}>去改这条接口</button>
            </div>
            <div className="live-requests">
              <h3>这一条的真实请求地址（随令牌实时变化）</h3>
              {selected
                ? <LiveRequestBlock portal={portal} item={selected} token={token} showToken={showToken} detailed />
                : <p className="hint">选择接口后显示。</p>}
              <p className="hint">按接口登记拼出；若请求脚本改写了请求内容，以返回结果的「请求信息」「请求头」为准。</p>
            </div>
          </section>

          {debugResult && (
            <section className="card result-panel">
              <div className="card-heading">
                <h2>调试结果：{debugResult.display_name || debugResult.name}</h2>
                <span className={`badge ${debugResult.status >= 200 && debugResult.status < 300 && !debugResult.error ? 'ok' : 'bad'}`}>
                  {debugResult.status || 'ERR'}
                </span>
              </div>
              <p className="hint">耗时 {debugResult.elapsed_ms}ms · 下面按「返回内容 / 返回头 / 请求信息 / 请求头」分 tab 展示。</p>
              {debugResult.error && <p className="error">{debugResult.error}</p>}
              <ResultTabs result={debugResult} token={singleToken} showToken={showToken} />
            </section>
          )}
        </>
      )}

      {tab === 'preview' && (
        <section className="card">
          <div className="card-heading">
            <div>
              <h2>请求预览（只读）</h2>
              <p className="hint">按当前登记配置拼出的实际地址，JWT 已打码；要修改请去「接口配置」页。</p>
            </div>
            <button type="button" onClick={() => onGoSection?.('apis', { api: selectedAPI })}>去接口配置</button>
          </div>
          <label className="wide-field">选择接口
            <select value={selectedAPI} onChange={(event) => changeSelectedAPI(event.target.value)}>
              {apis.map((item) => (
                <option key={item.name} value={item.name}>{item.display_name || item.name}（{item.name}）</option>
              ))}
            </select>
          </label>
          <h3>对标接口 / 实际接口</h3>
          <pre className="request-preview">{urls?.reference || '—'}</pre>
          <pre className="request-preview">{urls?.actual || '—'}</pre>
          <h3>完整请求预览</h3>
          <pre className="request-preview">{preview}</pre>
          <h3>执行顺序概览（{apis.length} 条）</h3>
          <div className="table-scroll">
            <table className="config-table">
              <thead>
                <tr><th>顺序</th><th>接口</th><th>对标接口</th><th>实际地址</th><th>状态</th></tr>
              </thead>
              <tbody>
                {apis.map((item, index) => {
                  const host = (item.base_url || portal?.base_url || '').replace(/\/+$/, '');
                  return (
                    <tr key={item.name}>
                      <td>{index + 1} · {item.sort_order}</td>
                      <td>{item.display_name || item.name}<div className="subtext"><code>{item.name}</code></div></td>
                      <td className="address">{item.reference_path || item.path}</td>
                      <td className="address">{item.method} {host}{item.path}</td>
                      <td><span className={`dot ${item.enabled ? 'on' : ''}`} />{item.enabled ? '启用' : '停用'}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {tab === 'contract' && (
        <>
          <section className="card pipeline-card">
            <div className="card-heading">
              <div>
                <h2>A → B → C 接入约定</h2>
                <p className="hint">A 只配两个参数，B 只配一个服务地址，剩下的都在 C 里按接口顺序跑完。</p>
              </div>
              <span className="badge ok">当前实例已约定</span>
            </div>
            <div className="pipeline">
              <div className="pipeline-step">
                <span className="pipeline-tag">A</span>
                <strong>页面嵌入方（数据门户）</strong>
                <p>在页面 URL 上写死实例名，并按约定带出令牌参数。</p>
                <code className="convention-code">portal={portalName}</code>
                <code className="convention-code">{tokenParam}=&lt;JWT&gt;</code>
              </div>
              <span className="pipeline-arrow" aria-hidden="true">→</span>
              <div className="pipeline-step">
                <span className="pipeline-tag">B</span>
                <strong>go-table1</strong>
                <p>系统总体只配置一个 WhoToken 服务地址；把收到的请求镜像原样转给 C，不认识门户语义，也不执行脚本。</p>
                <code className="convention-code">POST /whotoken/v1/aggregate</code>
                <code className="convention-code">request: 原始请求镜像</code>
              </div>
              <span className="pipeline-arrow" aria-hidden="true">→</span>
              <div className="pipeline-step">
                <span className="pipeline-tag">C</span>
                <strong>WhoToken</strong>
                <p>按 <code>portal</code> 直接命中实例，按接口顺序逐条发起请求；每条接口的请求与结果各由一段脚本处理。</p>
                <span className="pipeline-stat">{enabledAPIs.length} 条接口 · 顺序执行</span>
                <span className="pipeline-stat">结果列表 → B 页面变量池</span>
              </div>
            </div>
            <pre className="request-preview pipeline-url">{exampleURL}</pre>
          </section>

          <section className="card">
            <div className="card-heading">
              <div>
                <h2>两段脚本契约</h2>
                <p className="hint">脚本只做纯计算；HTTP 调用、超时、令牌打码与失败隔离都由 C 的 Go 侧负责。</p>
              </div>
              <button type="button" onClick={() => onGoSection?.('apis')}>去接口配置</button>
            </div>
            <pre className="request-preview">{SCRIPT_CONTRACT}</pre>
          </section>
        </>
      )}
    </div>
  );
}
