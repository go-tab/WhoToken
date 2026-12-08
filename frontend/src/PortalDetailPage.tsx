import { useCallback, useEffect, useState } from 'react';
import { api } from './api';
import { draftFromPortal } from './PortalListPage';
import { portalBodyFrom, sourceLabel, tokenParamOf } from './portalShared';
import type { PortalDraft, PortalSection, PortalView } from './types';

interface Props {
  portalName: string;
  onPortalRenamed?: (name: string) => void;
  onGoSection?: (section: PortalSection, query?: Record<string, string>) => void;
}

// 独立的「实例配置」页：只管实例本身的字段，不夹带接口登记与调试内容。
export default function PortalDetailPage({ portalName, onPortalRenamed, onGoSection }: Props) {
  const [portal, setPortal] = useState<PortalView | null>(null);
  const [portalDraft, setPortalDraft] = useState<PortalDraft | null>(null);
  const [tokenParam, setTokenParam] = useState('jeecgtoken');
  const [status, setStatus] = useState('尚未载入实例');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const load = useCallback(async () => {
    setStatus('载入中…');
    setError('');
    try {
      // 用清单接口读取，避免在配置页触发起始接口的自动初始化。
      const data = await api<{ portals: PortalView[] }>('/whotoken/v1/portals');
      const found = data.portals.find((item) => item.name === portalName);
      if (!found) throw new Error(`实例 ${portalName} 不存在`);
      setPortal(found);
      setPortalDraft(draftFromPortal(found));
      setTokenParam(tokenParamOf(found));
      setStatus(`已载入实例 · 来源${sourceLabel(found.source)} · ${found.enabled ? '启用' : '停用'}`);
    } catch (err) {
      setStatus('载入失败');
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [portalName]);

  useEffect(() => {
    void load();
  }, [load]);

  const updatePortalDraft = (field: keyof PortalDraft, value: string | boolean) => {
    setPortalDraft((prev) => (prev ? ({ ...prev, [field]: value } as PortalDraft) : prev));
  };

  const focusInstanceHost = () => {
    const field = document.getElementById('instance-base-url');
    if (field instanceof HTMLInputElement) {
      field.scrollIntoView({ behavior: 'smooth', block: 'center' });
      field.focus();
      field.select();
    }
  };

  const savePortalDraft = async () => {
    if (!portalDraft || !portal) return;
    setSaving(true);
    setError('');
    setNotice('');
    try {
      const body = portalBodyFrom(portalDraft);
      if (portal.source === 'yaml') {
        // 默认 YAML 实例只读：同名 POST 生成自定义覆盖配置，改名即另存新实例。
        await api<PortalView>('/whotoken/v1/portals', { method: 'POST', body });
      } else {
        await api<PortalView>(`/whotoken/v1/portals/${encodeURIComponent(portalName)}`, { method: 'PUT', body });
      }
      const renamed = body.name.trim() !== portalName;
      if (renamed) {
        if (onPortalRenamed) {
          onPortalRenamed(body.name.trim());
        } else {
          setError('实例已改名，请返回配置清单重新进入。');
        }
      } else {
        setNotice('已保存实例信息 · host 与令牌参数立即生效');
        await load();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="app">
      <header>
        <h1>实例配置 · {portal?.display_name || portalName}</h1>
        <p>这一页只放实例本身的字段：host / base_url、令牌参数、验真路径等。接口登记在「接口配置」页，调用与结果在「调试台」。</p>
      </header>

      <section
        className="card"
        id="instance-editor"
        onContextMenu={(event) => { event.preventDefault(); focusInstanceHost(); }}
      >
        <div className="card-heading">
          <div>
            <h2>实例信息与 host（可直接修改）</h2>
            <p className="hint">服务地址 host 就在这里改：实例 <code>base_url</code> 是「对标接口模式」下所有接口的默认 host；接口也可以单独覆盖 host。</p>
          </div>
          <span className={`badge ${portal?.source === 'yaml' ? '' : 'ok'}`}>{portal ? sourceLabel(portal.source) : '—'}</span>
        </div>
        {portalDraft ? (
          <>
            <div className="form-grid">
              <label>实例名（也是 portal 参数）
                <input
                  value={portalDraft.name}
                  onChange={(event) => updatePortalDraft('name', event.target.value)}
                  placeholder="tmicboot"
                />
              </label>
              <label>显示名
                <input value={portalDraft.display_name} onChange={(event) => updatePortalDraft('display_name', event.target.value)} />
              </label>
              <label>分类标签
                <input value={portalDraft.category} onChange={(event) => updatePortalDraft('category', event.target.value)} />
              </label>
              <label>处理方式 / 模板类型
                <input value={portalDraft.kind} onChange={(event) => updatePortalDraft('kind', event.target.value)} placeholder="jeecg / ruoyi" />
              </label>
              <label>超时（毫秒）
                <input value={portalDraft.timeout_ms} onChange={(event) => updatePortalDraft('timeout_ms', event.target.value)} />
              </label>
              <label className="wide-field">服务地址 host / base_url
                <input
                  id="instance-base-url"
                  value={portalDraft.base_url}
                  onChange={(event) => updatePortalDraft('base_url', event.target.value)}
                  placeholder="http://127.0.0.1:8080/jeecg-boot"
                />
              </label>
              <label className="wide-field">验真路径
                <input value={portalDraft.introspect_path} onChange={(event) => updatePortalDraft('introspect_path', event.target.value)} />
              </label>
              <label className="wide-field">令牌解析来源 token_sources（逗号分隔）
                <input
                  value={portalDraft.token_sources}
                  onChange={(event) => updatePortalDraft('token_sources', event.target.value)}
                  placeholder="query:tmicboot, header:X-Access-Token"
                />
              </label>
              <p className="hint wide-field">第一个 <code>query:</code> 项的参数名就是 A 用的令牌参数（当前 <code>{tokenParam}</code>）；保存后立即生效。</p>
              <label>thirdType
                <input value={portalDraft.third_type} onChange={(event) => updatePortalDraft('third_type', event.target.value)} />
              </label>
              <label>tenantId
                <input value={portalDraft.tenant_id} onChange={(event) => updatePortalDraft('tenant_id', event.target.value)} />
              </label>
              <label className="wide-field">扩展字段 extra_json
                <textarea rows={2} value={portalDraft.extra_json} onChange={(event) => updatePortalDraft('extra_json', event.target.value)} />
              </label>
              <label className="checkbox-field">
                <input
                  type="checkbox"
                  checked={portalDraft.enabled}
                  onChange={(event) => updatePortalDraft('enabled', event.target.checked)}
                />
                启用该实例
              </label>
            </div>
            {portal?.source === 'yaml' && (
              <p className="hint">默认（YAML）实例只读：保存会生成同名自定义覆盖配置；改名即另存为新实例，YAML 文件不变。</p>
            )}
            {error && <p className="error">{error}</p>}
            {notice && <p className="notice">{notice}</p>}
            <div className="actions actions-wide">
              <button type="button" className="primary" disabled={saving} onClick={() => void savePortalDraft()}>
                {saving ? '保存中…' : '保存实例信息'}
              </button>
              <button
                type="button"
                onClick={() => {
                  setPortalDraft(portal ? draftFromPortal(portal) : null);
                  setError('');
                  setNotice('');
                }}
              >
                还原
              </button>
              <button type="button" onClick={() => onGoSection?.('apis')}>去接口配置</button>
              <button type="button" onClick={() => onGoSection?.('debug')}>去调试台</button>
            </div>
          </>
        ) : (
          <p className="hint">实例信息载入中…</p>
        )}
      </section>

      <section className="card">
        <div className="card-heading">
          <div>
            <h2>当前生效摘要（只读）</h2>
            <p className="hint">下方内容来自服务端合并后的配置，修改请回到上面的表单。</p>
          </div>
          <span className="hint">{status}</span>
        </div>
        {portal && (
          <dl className="summary-dl">
            <dt>实例名</dt><dd><code>{portal.name}</code></dd>
            <dt>来源</dt><dd>{sourceLabel(portal.source)}</dd>
            <dt>状态</dt><dd>{portal.enabled ? '启用' : '停用'}</dd>
            <dt>分类 / 处理方式</dt><dd>{portal.category || '—'} / {portal.kind}</dd>
            <dt>服务地址 host</dt><dd>{portal.base_url || '—'}</dd>
            <dt>验真路径</dt><dd>{portal.introspect_path || '—'}</dd>
            <dt>令牌参数</dt><dd><code>{tokenParam}</code></dd>
            <dt>令牌来源</dt><dd>{portal.token_sources.join('、') || '—'}</dd>
          </dl>
        )}
        <p className="hint">右键本页卡片可直接跳到 host 输入框；接口与调试内容不放在这一页。</p>
      </section>
    </div>
  );
}
