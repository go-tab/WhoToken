import { useCallback, useEffect, useState } from 'react';
import type { MouseEvent as ReactMouseEvent } from 'react';
import CodeMirror from '@uiw/react-codemirror';
import { javascript } from '@codemirror/lang-javascript';
import { oneDark } from '@codemirror/theme-one-dark';
import { EditorView } from '@codemirror/view';
import { api } from './api';
import {
  apiBodyFrom, draftFromAPI, emptyAPIDraft, previewOf, readSelectedAPI,
  SCRIPT_CONTRACT, sourceLabel, tokenParamOf, urlPair, writeSelectedAPI,
} from './portalShared';
import type { APIActualMode, APIDraft, PortalAPI, PortalAPIsData, PortalSection, PortalView } from './types';

interface Props {
  portalName: string;
  onGoSection?: (section: PortalSection, query?: Record<string, string>) => void;
}

type EditorTab = 'basic' | 'request' | 'response';
type ContextMenuState = { name: string; x: number; y: number } | null;

const editorExtensions = [javascript(), EditorView.lineWrapping];

// 独立的「接口配置」页：只管接口登记与两段脚本，不放实例表单，也不放调用结果。
export default function PortalAPIsPage({ portalName, onGoSection }: Props) {
  const [portal, setPortal] = useState<PortalView | null>(null);
  const [tokenParam, setTokenParam] = useState('jeecgtoken');
  const [apis, setApis] = useState<PortalAPI[]>([]);
  const [draft, setDraft] = useState<APIDraft | null>(null);
  const [draftOriginalName, setDraftOriginalName] = useState('');
  const [editorTab, setEditorTab] = useState<EditorTab>('basic');
  const [contextMenu, setContextMenu] = useState<ContextMenuState>(null);
  const [status, setStatus] = useState('尚未载入接口');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [saving, setSaving] = useState(false);

  const applySelection = useCallback((name: string, list: PortalAPI[]) => {
    const found = list.find((item) => item.name === name) || (name ? undefined : list[0]);
    setDraft(found ? draftFromAPI(found) : null);
    setDraftOriginalName(found?.name || '');
  }, []);

  const load = useCallback(async (preferredName?: string) => {
    setStatus('载入中…');
    setError('');
    try {
      const data = await api<PortalAPIsData>(`/whotoken/v1/portals/${encodeURIComponent(portalName)}/apis`);
      setPortal(data.portal);
      setTokenParam(data.token_param || tokenParamOf(data.portal));
      setApis(data.apis);
      const wanted = preferredName ?? readSelectedAPI();
      const chosen = data.apis.find((item) => item.name === wanted) || data.apis[0];
      const chosenName = chosen?.name || '';
      writeSelectedAPI(chosenName, true);
      applySelection(chosenName, data.apis);
      const enabledCount = data.apis.filter((item) => item.enabled).length;
      setStatus(`共 ${data.apis.length} 条接口 · ${enabledCount} 条启用`);
    } catch (err) {
      setStatus('载入失败');
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [portalName, applySelection]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    const onChange = () => applySelection(readSelectedAPI(), apis);
    window.addEventListener('popstate', onChange);
    return () => window.removeEventListener('popstate', onChange);
  }, [apis, applySelection]);

  useEffect(() => {
    if (!contextMenu) return;
    const close = () => setContextMenu(null);
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') close(); };
    window.addEventListener('click', close);
    window.addEventListener('keydown', onKey);
    window.addEventListener('resize', close);
    return () => {
      window.removeEventListener('click', close);
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('resize', close);
    };
  }, [contextMenu]);

  const openContextMenu = (event: ReactMouseEvent, name: string) => {
    event.preventDefault();
    event.stopPropagation();
    setContextMenu({
      name,
      x: Math.max(8, Math.min(event.clientX, window.innerWidth - 240)),
      y: Math.max(8, Math.min(event.clientY, window.innerHeight - 300)),
    });
  };

  const scrollToEditor = () => {
    document.getElementById('api-editor')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
  };

  const selectAPI = (name: string) => {
    if (!apis.some((item) => item.name === name)) return;
    writeSelectedAPI(name, false);
    applySelection(name, apis);
    setNotice('');
  };

  // 右键「修改」直接定位到指定接口与指定编辑页，所有接口都走同一入口。
  const editAPI = (name: string, tab: EditorTab = 'basic') => {
    selectAPI(name);
    setEditorTab(tab);
    setContextMenu(null);
    setNotice('');
    scrollToEditor();
  };

  const openCreate = () => {
    writeSelectedAPI('', false);
    const maxOrder = apis.reduce((max, item) => Math.max(max, item.sort_order), 0);
    setDraft(emptyAPIDraft(portal?.introspect_path || '/', maxOrder + 10));
    setDraftOriginalName('');
    setEditorTab('basic');
    setError('');
    setNotice('');
    scrollToEditor();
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
    setDraft((prev) => {
      if (!prev) return prev;
      const next = { ...prev, [field]: value } as APIDraft;
      // 手改实际路径 / host 即视为自定义实际地址；对标模式下改对标路径要同步实际路径。
      if (field === 'path' || field === 'base_url') next.actual_mode = 'custom';
      if (field === 'reference_path' && prev.actual_mode === 'reference') next.path = String(value);
      return next;
    });
  };

  const setActualMode = (mode: APIActualMode) => {
    setDraft((prev) => {
      if (!prev) return prev;
      if (mode === 'reference') {
        return { ...prev, actual_mode: 'reference', path: prev.reference_path, base_url: '' };
      }
      return { ...prev, actual_mode: 'custom' };
    });
  };

  const saveDraft = async () => {
    if (!draft) return;
    setSaving(true);
    setError('');
    setNotice('');
    try {
      const body = apiBodyFrom(draft);
      if (draftOriginalName) {
        await api<PortalAPI>(`/whotoken/v1/portals/${encodeURIComponent(portalName)}/apis/${encodeURIComponent(draftOriginalName)}`, {
          method: 'PUT', body,
        });
      } else {
        await api<PortalAPI>(`/whotoken/v1/portals/${encodeURIComponent(portalName)}/apis`, { method: 'POST', body });
      }
      setNotice('已保存 · 下一次请求立即生效');
      await load(body.name);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  // 右键快捷操作也走同一套 CRUD，保证任何接口的所有字段都能改。
  const resetToReference = async (name: string) => {
    const item = apis.find((apiItem) => apiItem.name === name);
    if (!item) return;
    setContextMenu(null);
    setError('');
    try {
      const next = draftFromAPI(item);
      next.path = next.reference_path;
      next.base_url = '';
      next.actual_mode = 'reference';
      await api<PortalAPI>(`/whotoken/v1/portals/${encodeURIComponent(portalName)}/apis/${encodeURIComponent(name)}`, {
        method: 'PUT', body: apiBodyFrom(next),
      });
      await load(name);
      editAPI(name, 'basic');
      setNotice(`「${name}」已恢复对标接口模式`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const toggleAPIEnabled = async (item: PortalAPI) => {
    setContextMenu(null);
    setError('');
    try {
      const next = draftFromAPI(item);
      next.enabled = !item.enabled;
      await api<PortalAPI>(`/whotoken/v1/portals/${encodeURIComponent(portalName)}/apis/${encodeURIComponent(item.name)}`, {
        method: 'PUT', body: apiBodyFrom(next),
      });
      await load(draftOriginalName || undefined);
      setNotice(`「${item.name}」已${next.enabled ? '启用' : '停用'}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const deleteAPIByName = async (name: string) => {
    if (!window.confirm(`删除接口「${name}」？`)) return;
    setContextMenu(null);
    setError('');
    try {
      await api(`/whotoken/v1/portals/${encodeURIComponent(portalName)}/apis/${encodeURIComponent(name)}`, {
        method: 'DELETE',
      });
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const validateDraft = async () => {
    if (!draft) return;
    setSaving(true);
    setError('');
    setNotice('校验中…');
    try {
      await api<{ valid: boolean }>('/whotoken/v1/scripts/validate', {
        method: 'POST',
        body: { request_script: draft.request_script, response_script: draft.response_script },
      });
      setNotice('两段脚本编译通过');
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setNotice('');
    } finally {
      setSaving(false);
    }
  };

  const applyTemplate = async () => {
    if (!window.confirm('套用模板会替换当前实例的全部接口登记（含对标接口与实际接口），确认继续？')) return;
    setError('');
    setNotice('');
    try {
      await api(`/whotoken/v1/portals/${encodeURIComponent(portalName)}/apis/template`, { method: 'POST' });
      setNotice('已按模板重建默认接口列表');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const debugAPI = (name: string) => {
    setContextMenu(null);
    if (onGoSection) {
      onGoSection('debug', { api: name });
    } else {
      setNotice('请切到「调试台」页面运行该接口');
    }
  };

  const preview = draft ? previewOf(portal, draft) : '选择一个接口后显示请求预览。';
  const urls = draft ? urlPair(portal, draft) : null;
  const menuAPI = contextMenu ? apis.find((item) => item.name === contextMenu.name) : undefined;

  return (
    <div className="app">
      <header>
        <h1>接口配置 · {portal?.display_name || portalName}</h1>
        <p>这一页只登记接口：对标接口（模板功能点）、实际接口（含 host）、两段脚本与执行顺序。实例字段在「实例配置」页，调用结果在「调试台」。</p>
      </header>

      <section className="card">
        <div className="toolbar">
          <button type="button" className="primary" onClick={openCreate}>新增接口</button>
          <button type="button" onClick={() => void applyTemplate()}>套用默认模板</button>
          <button type="button" onClick={() => onGoSection?.('instance')}>去实例配置</button>
          <button type="button" onClick={() => onGoSection?.('debug')}>去调试台</button>
        </div>
        <p className="hint">{status} · 选中接口以地址栏 <code>?api=</code> 为准，刷新与分享都能定位。</p>
        {notice && <p className="notice">{notice}</p>}
        {error && <p className="error">{error}</p>}
      </section>

      <div className="layout detail-layout">
        <aside className="sidebar">
          <section className="side-card">
            <h2>实例摘要（只读）</h2>
            <p className="instance-name"><code>{portalName}</code></p>
            {portal && (
              <dl className="compact-dl">
                <dt>来源</dt><dd>{sourceLabel(portal.source)}</dd>
                <dt>host</dt><dd>{portal.base_url || '—'}</dd>
                <dt>令牌参数</dt><dd>{tokenParam}</dd>
                <dt>状态</dt><dd>{portal.enabled ? '启用' : '停用'}</dd>
              </dl>
            )}
            <div className="toolbar toolbar-tight">
              <button type="button" onClick={() => onGoSection?.('instance')}>修改 host</button>
            </div>
          </section>

          <nav className="portal-nav">
            <h2>接口执行顺序</h2>
            <p className="hint">启用的接口按排序值从上到下逐个请求；右键任意接口（或点 ⋯）即可修改全部字段与两段脚本。</p>
            {apis.length ? (
              <div className="api-list">
                {apis.map((item, index) => {
                  const referencePath = item.reference_path || item.path;
                  const custom = item.path.trim() !== referencePath.trim() || item.base_url.trim() !== '';
                  const host = (item.base_url || portal?.base_url || '').replace(/\/+$/, '');
                  return (
                    <div
                      key={item.name}
                      role="button"
                      tabIndex={0}
                      className={`api-item ${item.name === draftOriginalName ? 'active' : ''} ${item.enabled ? '' : 'muted'}`}
                      onClick={() => selectAPI(item.name)}
                      onKeyDown={(event) => {
                        if (event.key === 'Enter' || event.key === ' ') {
                          event.preventDefault();
                          selectAPI(item.name);
                        }
                      }}
                      onContextMenu={(event) => openContextMenu(event, item.name)}
                    >
                      <span className="order-no">{index + 1}</span>
                      <span className="api-main">
                        <span className="portal-name">
                          <span className={`dot ${item.enabled ? 'on' : ''}`} />
                          {item.display_name || item.name}
                          <span className={`api-mode ${custom ? 'custom' : ''}`}>{custom ? '自定义' : '对标模式'}</span>
                        </span>
                        <span className="api-path"><span className="api-path-label">对标</span> {item.method} {referencePath}</span>
                        <span className="api-path"><span className="api-path-label">实际</span> {item.method} {host || '<未配置 host>'}{item.path}</span>
                        <span className="script-flags">
                          <span className={item.request_script ? 'flag on' : 'flag'}>请求脚本</span>
                          <span className={item.response_script ? 'flag on' : 'flag'}>结果脚本</span>
                        </span>
                      </span>
                      <button
                        type="button"
                        className="api-more"
                        title="修改这条接口"
                        aria-label={`修改接口 ${item.name}`}
                        onClick={(event) => {
                          event.stopPropagation();
                          const rect = event.currentTarget.getBoundingClientRect();
                          setContextMenu({
                            name: item.name,
                            x: Math.max(8, Math.min(rect.right - 232, window.innerWidth - 240)),
                            y: Math.max(8, Math.min(rect.bottom + 4, window.innerHeight - 300)),
                          });
                        }}
                      >
                        ⋯
                      </button>
                    </div>
                  );
                })}
              </div>
            ) : (
              <p className="hint">还没有接口，点击「新增接口」或「套用默认模板」。</p>
            )}
          </nav>
        </aside>

        <main className="content">
          <section className="card manage-panel" id="api-editor">
            <div className="card-heading manage-heading">
              <div>
                <h2>接口配置与两段脚本（{apis.length} 条）</h2>
                <p className="hint">右键左侧任意接口，或点接口右侧的 ⋯，都能直接修改该接口的全部字段。</p>
              </div>
            </div>
            {draft ? (
              <>
                <h3>{draftOriginalName ? `接口配置：${draftOriginalName}` : '新增接口'}</h3>
                <p className="hint">接口标识是同一实例内的唯一键；改名后地址栏会同步更新。对标接口是模板功能点，实际接口是运行时真正请求的地址。</p>
                <div className="script-tabs">
                  {([
                    ['basic', '基础配置 / 对标与实际接口'],
                    ['request', '① 请求脚本 build'],
                    ['response', '② 结果脚本 handle'],
                  ] as [EditorTab, string][]).map(([key, label]) => (
                    <button
                      key={key}
                      type="button"
                      className={`script-tab ${editorTab === key ? 'active' : ''}`}
                      onClick={() => setEditorTab(key)}
                    >
                      {label}
                    </button>
                  ))}
                </div>

                {editorTab === 'basic' && (
                  <>
                    <div className="editor-block">
                      <h4>① 对标接口（模板功能点）</h4>
                      <p className="hint">模板给出的标准功能点路径。现场为安全原因改了 API 名称时，这里仍保留标准路径，功能点不变。</p>
                      <label className="wide-field">对标接口路径 reference_path
                        <input
                          value={draft.reference_path}
                          onChange={(event) => updateDraft('reference_path', event.target.value)}
                          placeholder="/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}"
                        />
                      </label>
                      {urls && <pre className="request-preview">{urls.reference}</pre>}
                    </div>

                    <div className="editor-block">
                      <h4>② 实际接口（运行时真实地址，含 host）</h4>
                      <p className="hint">默认「对标接口模式」：实际路径取对标路径，host 取实例服务地址（在「实例配置」页改）。现场改名或换主机时切到「自定义实际地址」。</p>
                      <div className="mode-switch">
                        <label className="radio-field">
                          <input type="radio" checked={draft.actual_mode === 'reference'} onChange={() => setActualMode('reference')} />
                          对标接口模式（默认，实际接口跟随对标接口）
                        </label>
                        <label className="radio-field">
                          <input type="radio" checked={draft.actual_mode === 'custom'} onChange={() => setActualMode('custom')} />
                          自定义实际地址（现场改了 API 名 / host）
                        </label>
                      </div>
                      <div className="form-grid">
                        <label>请求方法
                          <select value={draft.method} onChange={(event) => updateDraft('method', event.target.value)}>
                            {['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD'].map((method) => (
                              <option key={method} value={method}>{method}</option>
                            ))}
                          </select>
                        </label>
                        <label>实际接口路径 path
                          <input
                            value={draft.path}
                            onChange={(event) => updateDraft('path', event.target.value)}
                            placeholder="/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}"
                          />
                        </label>
                        <label className="wide-field">实际接口 host 覆盖 base_url（留空跟随实例 {portal?.base_url || '—'}）
                          <input
                            value={draft.base_url}
                            onChange={(event) => updateDraft('base_url', event.target.value)}
                            placeholder="http://127.0.0.1:8080/jeecg-boot"
                          />
                        </label>
                        <div className="wide-field url-preview">
                          <span className="field-label">完整实际地址（JWT 打码）</span>
                          {urls && <pre className="request-preview">{urls.actual}</pre>}
                        </div>
                      </div>
                    </div>

                    <div className="editor-block">
                      <h4>③ 通用配置</h4>
                      <div className="form-grid">
                        <label>接口标识
                          <input value={draft.name} onChange={(event) => updateDraft('name', event.target.value)} placeholder="introspect / identity / org" />
                        </label>
                        <label>显示名
                          <input value={draft.display_name} onChange={(event) => updateDraft('display_name', event.target.value)} placeholder="令牌验真" />
                        </label>
                        <label>用途
                          <input value={draft.purpose} onChange={(event) => updateDraft('purpose', event.target.value)} placeholder="验真 / 身份 / 组织" />
                        </label>
                        <label>排序值（小的先执行）
                          <input value={draft.sort_order} onChange={(event) => updateDraft('sort_order', event.target.value)} />
                        </label>
                        <label className="wide-field">对标字段 targets（逗号分隔）
                          <input value={draft.targets} onChange={(event) => updateDraft('targets', event.target.value)} placeholder="valid, username, realname" />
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
                          <input type="checkbox" checked={draft.enabled} onChange={(event) => updateDraft('enabled', event.target.checked)} />
                          启用该接口
                        </label>
                      </div>
                    </div>
                  </>
                )}

                {editorTab === 'request' && (
                  <div className="script-editor">
                    <p className="hint">从请求镜像里解析约定令牌（如 <code>{tokenParam}=xxxx</code>），组装这一条接口的请求。返回 <code>{'{ token, method, path, base_url?, headers, body }'}</code>；<code>base_url</code> 留空则沿用登记的 host 覆盖 / 实例 host。</p>
                    <CodeMirror
                      className="rule-code-editor"
                      value={draft.request_script}
                      height="300px"
                      theme={oneDark}
                      extensions={editorExtensions}
                      onChange={(value) => updateDraft('request_script', value)}
                    />
                  </div>
                )}

                {editorTab === 'response' && (
                  <div className="script-editor">
                    <p className="hint">拿到这一条接口的返回值后按脚本加工，返回任意 JSON；留空则原样放进 <code>apis[].output</code>。</p>
                    <CodeMirror
                      className="rule-code-editor"
                      value={draft.response_script}
                      height="300px"
                      theme={oneDark}
                      extensions={editorExtensions}
                      onChange={(value) => updateDraft('response_script', value)}
                    />
                  </div>
                )}

                <div className="actions actions-wide">
                  <button type="button" className="primary" disabled={saving} onClick={() => void saveDraft()}>
                    {saving ? '保存中…' : '保存接口'}
                  </button>
                  <button type="button" disabled={saving} onClick={() => void validateDraft()}>校验脚本</button>
                  <button type="button" onClick={cancelDraft}>取消</button>
                  {draftOriginalName && (
                    <button type="button" onClick={() => debugAPI(draftOriginalName)}>在调试台跑这条接口</button>
                  )}
                  {draftOriginalName && <button type="button" onClick={() => void deleteAPIByName(draftOriginalName)}>删除接口</button>}
                </div>
              </>
            ) : (
              <p className="hint">点击「新增接口」，或右键任意接口打开修改菜单。</p>
            )}
          </section>

          <section className="card">
            <div className="card-heading">
              <h2>请求预览</h2>
              <span className="hint">JWT 已打码；显示当前选中接口的实际地址（含 host）。</span>
            </div>
            <pre className="request-preview">{preview}</pre>
          </section>

          <details className="card rule-doc">
            <summary>两层接口定义与两段脚本契约速查</summary>
            <pre>{SCRIPT_CONTRACT}</pre>
            <p className="hint">脚本只做纯计算，不能发网络请求；HTTP 调用、超时、令牌打码与失败隔离都由 C 的 Go 侧负责。</p>
          </details>
        </main>
      </div>

      {contextMenu && (
        <div className="context-menu" style={{ left: contextMenu.x, top: contextMenu.y }} role="menu">
          <div className="context-menu-title">接口：{contextMenu.name}</div>
          <button type="button" role="menuitem" onClick={() => editAPI(contextMenu.name, 'basic')}>修改基础配置 / 对标与实际接口</button>
          <button type="button" role="menuitem" onClick={() => editAPI(contextMenu.name, 'request')}>修改请求脚本 build</button>
          <button type="button" role="menuitem" onClick={() => editAPI(contextMenu.name, 'response')}>修改结果脚本 handle</button>
          <button type="button" role="menuitem" onClick={() => void resetToReference(contextMenu.name)}>恢复对标接口模式</button>
          {menuAPI && (
            <button type="button" role="menuitem" onClick={() => void toggleAPIEnabled(menuAPI)}>
              {menuAPI.enabled ? '停用该接口' : '启用该接口'}
            </button>
          )}
          <button type="button" role="menuitem" onClick={() => debugAPI(contextMenu.name)}>在调试台跑这条接口</button>
          <button type="button" role="menuitem" className="danger" onClick={() => void deleteAPIByName(contextMenu.name)}>删除接口</button>
        </div>
      )}
    </div>
  );
}
