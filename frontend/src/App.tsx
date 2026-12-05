import { useCallback, useEffect, useState } from 'react';
import { api } from './api';
import PortalDetailPage from './PortalDetailPage';
import PortalListPage from './PortalListPage';
import type { PortalView } from './types';
import './styles.css';

const BASE = '/whotoken/';

type Route = { page: 'list' } | { page: 'detail'; name: string };

interface PortalsData { portals: PortalView[] }

function readRoute(): Route {
  const path = window.location.pathname;
  if (!path.startsWith(BASE)) return { page: 'list' };
  const rest = path.slice(BASE.length);
  if (!rest.startsWith('portals/')) return { page: 'list' };
  const raw = rest.slice('portals/'.length).replace(/\/+$/, '');
  if (!raw) return { page: 'list' };
  try {
    return { page: 'detail', name: decodeURIComponent(raw) };
  } catch {
    return { page: 'list' };
  }
}

function detailPath(name: string): string {
  return `${BASE}portals/${encodeURIComponent(name)}`;
}

function go(path: string): void {
  const url = new URL(path, window.location.href);
  const next = `${url.pathname}${url.search}${url.hash}`;
  const current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
  if (next === current) return;
  window.history.pushState(null, '', next);
  window.dispatchEvent(new Event('popstate'));
}

// 项目级左侧导航常驻：清单与各实例入口随时可达，页面内不必各自做返回。
function GlobalNav({ route, portals, onOpen }: {
  route: Route;
  portals: PortalView[];
  onOpen: (name: string) => void;
}) {
  const activeName = route.page === 'detail' ? route.name : '';
  return (
    <aside className="global-nav">
      <button type="button" className="nav-brand" onClick={() => go(BASE)}>WhoToken 调试台</button>
      <nav className="nav-sections" aria-label="项目导航">
        <div className="nav-section">
          <span className="nav-label">导航</span>
          <button
            type="button"
            className={`nav-item ${route.page === 'list' ? 'active' : ''}`}
            onClick={() => go(BASE)}
          >
            配置清单
          </button>
        </div>
        <div className="nav-section">
          <span className="nav-label">实例 · {portals.length}</span>
          {portals.length ? (
            <div className="nav-list">
              {portals.map((portal) => (
                <button
                  key={portal.name}
                  type="button"
                  title={portal.name}
                  className={`nav-item ${portal.name === activeName ? 'active' : ''}`}
                  onClick={() => { if (portal.name !== activeName) onOpen(portal.name); }}
                >
                  <span className="nav-item-main">
                    <span className="nav-item-name">{portal.display_name || portal.name}</span>
                    <span className="nav-item-sub">{portal.name}</span>
                  </span>
                  <span className={`dot ${portal.enabled ? 'on' : ''}`} />
                </button>
              ))}
            </div>
          ) : (
            <p className="nav-empty">还没有实例，先在配置清单新增。</p>
          )}
        </div>
      </nav>
      <p className="nav-foot">点击任意实例直达详情，无需逐页返回。</p>
    </aside>
  );
}

export default function App() {
  const [route, setRoute] = useState<Route>(readRoute);
  const [portals, setPortals] = useState<PortalView[]>([]);

  const reloadPortals = useCallback(async () => {
    try {
      const data = await api<PortalsData>('/v1/portals');
      setPortals(data.portals);
    } catch {
      // 后端未就绪时导航仍可用，只是不列实例，不阻塞页面。
    }
  }, []);

  useEffect(() => {
    void reloadPortals();
  }, [reloadPortals]);

  useEffect(() => {
    const onChange = () => setRoute(readRoute());
    window.addEventListener('popstate', onChange);
    return () => window.removeEventListener('popstate', onChange);
  }, []);

  const onOpen = (name: string) => go(detailPath(name));

  return (
    <div className="shell">
      <GlobalNav route={route} portals={portals} onOpen={onOpen} />
      <main className="shell-content">
        {route.page === 'detail' ? (
          <PortalDetailPage portalName={route.name} onBack={() => go(BASE)} />
        ) : (
          <PortalListPage onOpen={onOpen} onPortalsChanged={() => void reloadPortals()} />
        )}
      </main>
    </div>
  );
}
