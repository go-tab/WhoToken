import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from './api';
import PortalAPIsPage from './PortalAPIsPage';
import PortalDebugPage from './PortalDebugPage';
import PortalDetailPage from './PortalDetailPage';
import PortalListPage from './PortalListPage';
import LoginPage from './LoginPage';
import UsersPage from './UsersPage';
import { isPortalUntested, sortPortalsForNav } from './portalMeta';
import type { PortalSection, PortalView, SessionView } from './types';
import './styles.css';

const BASE = '/whotoken/';
const MANUAL_LOGIN_KEY = 'whotoken_manual_login';

type Route = { page: 'list' } | { page: 'users' } | { page: 'portal'; name: string; section: PortalSection };

interface PortalsData { portals: PortalView[] }

const SECTION_LABEL: Record<PortalSection, string> = {
  instance: '实例配置',
  apis: '接口配置',
  debug: '调试台',
};

const SECTIONS: [PortalSection, string][] = [
  ['instance', '改 host / 令牌参数 / 实例全部字段'],
  ['apis', '对标与实际接口 / 两段脚本'],
  ['debug', '顺序调用 / 单接口调试 / 接入约定'],
];

// 三个页面各有独立路径；裸详情路径是实例配置页的简写。
function readRoute(): Route {
  const path = window.location.pathname;
  if (!path.startsWith(BASE)) return { page: 'list' };
  const rest = path.slice(BASE.length).replace(/\/+$/, '');
  if (rest === 'users') return { page: 'users' };
  if (!rest.startsWith('portals/')) return { page: 'list' };
  const parts = rest.slice('portals/'.length).split('/');
  if (!parts[0]) return { page: 'list' };
  try {
    const name = decodeURIComponent(parts[0]);
    const sub = parts[1] || '';
    let section: PortalSection = 'instance';
    if (sub === 'apis' || sub === 'debug') section = sub;
    // 兼容旧分享链接：裸详情路径带 ?api= 时按接口配置页打开。
    if (!sub && new URLSearchParams(window.location.search).has('api')) section = 'apis';
    return { page: 'portal', name, section };
  } catch {
    return { page: 'list' };
  }
}

function portalPath(name: string, section: PortalSection, query?: Record<string, string>): string {
  const suffix = section === 'instance' ? '' : `/${section}`;
  const search = query ? `?${new URLSearchParams(query).toString()}` : '';
  return `${BASE}portals/${encodeURIComponent(name)}${suffix}${search}`;
}

function go(path: string): void {
  const url = new URL(path, window.location.href);
  const next = `${url.pathname}${url.search}${url.hash}`;
  const current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
  if (next === current) return;
  window.history.pushState(null, '', next);
  window.dispatchEvent(new Event('popstate'));
}

// 字标：深色底 + 白色前半段 + 橙色高亮块后半段，与标签页 favicon 同款配色。
function BrandLogo() {
  return (
    <span className="brand-logo" aria-label="WhoToken">
      <span className="brand-who">Who</span>
      <span className="brand-token">Token</span>
    </span>
  );
}

// 项目级左侧导航常驻：清单与各实例入口随时可达，页面内不必各自做返回。
function GlobalNav({ route, portals, isAdmin, webLoginRequired, onOpen, onLogout }: {
  route: Route;
  portals: PortalView[];
  isAdmin: boolean;
  webLoginRequired: boolean;
  onOpen: (name: string) => void;
  onLogout: () => void;
}) {
  const activeName = route.page === 'portal' ? route.name : '';
  return (
    <aside className="global-nav">
      <button type="button" className="nav-brand" onClick={() => go(BASE)} title="返回配置清单">
        <BrandLogo />
        <span className="brand-sub">调试台</span>
      </button>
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
          {isAdmin && (
            <button
              type="button"
              className={`nav-item ${route.page === 'users' ? 'active' : ''}`}
              onClick={() => go(`${BASE}users`)}
            >
              用户管理
            </button>
          )}
        </div>
        <div className="nav-section">
          <span className="nav-label">实例 · {portals.length}</span>
          {portals.length ? (
            <div className="nav-list">
              {portals.map((portal) => (
                <button
                  key={portal.name}
                  type="button"
                  title={isPortalUntested(portal) ? `${portal.name}（未联调，暂不可进入）` : portal.name}
                  disabled={isPortalUntested(portal)}
                  className={`nav-item ${portal.name === activeName ? 'active' : ''} ${isPortalUntested(portal) ? 'is-untested' : ''}`}
                  onClick={() => {
                    if (isPortalUntested(portal)) return;
                    if (portal.name !== activeName) onOpen(portal.name);
                  }}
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
      <div className="nav-foot">
        <p>点击任意实例直达实例配置页，页面顶部可切换另外两个页面。</p>
        <button type="button" className="nav-logout" onClick={onLogout}>退出登录 / 切换账号</button>
        {!webLoginRequired && (
          <p>默认自动登录；退出后可改用其他账号，管理入口仍按角色授权。</p>
        )}
      </div>
    </aside>
  );
}

// 实例级页签：三个独立详情页之间切换，不再是堆在一起的调试页。
function PortalTabs({ name, section, onSwitch }: {
  name: string;
  section: PortalSection;
  onSwitch: (next: PortalSection) => void;
}) {
  return (
    <div className="portal-tabs">
      <div className="portal-tabs-head">
        <span className="portal-tabs-instance" title={name}><code>{name}</code></span>
        <span className="hint">实例配置、接口配置、调试台各自独立成页</span>
      </div>
      <div className="portal-tab-row" role="tablist" aria-label="实例页面">
        {SECTIONS.map(([key, description]) => (
          <button
            key={key}
            type="button"
            role="tab"
            aria-selected={section === key}
            className={`portal-tab ${section === key ? 'active' : ''}`}
            onClick={() => onSwitch(key)}
          >
            <strong>{SECTION_LABEL[key]}</strong>
            <span>{description}</span>
          </button>
        ))}
      </div>
    </div>
  );
}

export default function App() {
  const [route, setRoute] = useState<Route>(readRoute);
  const [portals, setPortals] = useState<PortalView[]>([]);
  const [session, setSession] = useState<SessionView | null>(null);
  const [manualLogin, setManualLogin] = useState(() => sessionStorage.getItem(MANUAL_LOGIN_KEY) === '1');

  const refreshSession = useCallback(async () => {
    try {
      const data = await api<SessionView>('/whotoken/v1/auth/session');
      setSession(data);
    } catch {
      setSession({ authenticated: false, web_login_required: true });
    }
  }, []);

  useEffect(() => {
    void refreshSession();
  }, [refreshSession]);

  const reloadPortals = useCallback(async () => {
    if (!session?.authenticated) return;
    try {
      const data = await api<PortalsData>('/whotoken/v1/portals');
      setPortals(data.portals);
    } catch {
      // 后端未就绪时导航仍可用，只是不列实例，不阻塞页面。
    }
  }, [session?.authenticated]);

  useEffect(() => {
    void reloadPortals();
  }, [reloadPortals]);

  useEffect(() => {
    const onChange = () => setRoute(readRoute());
    window.addEventListener('popstate', onChange);
    return () => window.removeEventListener('popstate', onChange);
  }, []);

  // 旧链接 /whotoken/portals/<name>?api=xxx 自动规范成接口配置页路径，保留选中的接口。
  useEffect(() => {
    if (route.page !== 'portal' || route.section !== 'apis') return;
    const expected = `${BASE}portals/${encodeURIComponent(route.name)}/apis`;
    if (window.location.pathname.replace(/\/+$/, '') === expected) return;
    const url = new URL(window.location.href);
    url.pathname = expected;
    window.history.replaceState(null, '', `${url.pathname}${url.search}${url.hash}`);
  }, [route]);

  // 标签页标题带上实例名与所在页面，多个标签并排时也能一眼分辨。
  useEffect(() => {
    document.title = route.page === 'portal'
      ? `WhoToken · ${route.name} · ${SECTION_LABEL[route.section]}`
      : route.page === 'users'
        ? 'WhoToken · 用户管理'
        : 'WhoToken · 调试台';
  }, [route]);

  const orderedPortals = useMemo(() => sortPortalsForNav(portals), [portals]);

  const onOpen = (name: string) => {
    // 未联调实例只保留清单里的编辑入口，不允许从导航/清单直接进入详情。
    const target = portals.find((item) => item.name === name);
    if (!target || isPortalUntested(target)) return;
    go(portalPath(name, 'instance'));
  };
  const onGoSection = useCallback((section: PortalSection, query?: Record<string, string>) => {
    if (route.page === 'portal') go(portalPath(route.name, section, query));
  }, [route]);

  if (session === null) {
    return <div className="login-screen"><p>载入中…</p></div>;
  }

  if (!session.authenticated) {
    return (
      <LoginPage
        webLoginRequired={session.web_login_required}
        manualMode={manualLogin}
        onSuccess={(next) => {
          setSession(next);
          if (window.location.pathname.replace(/\/+$/, '') === '/whotoken/login') go(BASE);
        }}
      />
    );
  }

  const logout = () => {
    void api('/whotoken/v1/auth/logout', { method: 'POST' })
      .catch(() => undefined)
      .finally(() => {
        sessionStorage.setItem(MANUAL_LOGIN_KEY, '1');
        setManualLogin(true);
        setPortals([]);
        setSession({ authenticated: false, web_login_required: session.web_login_required });
        go(BASE);
      });
  };

  return (
    <div className="shell">
      <GlobalNav
        route={route}
        portals={orderedPortals}
        isAdmin={session.role === 'admin'}
        webLoginRequired={session.web_login_required}
        onOpen={onOpen}
        onLogout={logout}
      />
      <main className="shell-content">
        {route.page === 'portal' ? (
          <>
            <PortalTabs
              name={route.name}
              section={route.section}
              onSwitch={(section) => onGoSection(section)}
            />
            {route.section === 'instance' && (
              <PortalDetailPage
                key={route.name}
                portalName={route.name}
                onPortalRenamed={(name) => go(portalPath(name, 'instance'))}
                onGoSection={onGoSection}
              />
            )}
            {route.section === 'apis' && (
              <PortalAPIsPage key={route.name} portalName={route.name} onGoSection={onGoSection} />
            )}
            {route.section === 'debug' && (
              <PortalDebugPage key={route.name} portalName={route.name} onGoSection={onGoSection} />
            )}
          </>
        ) : route.page === 'users' ? (
          <UsersPage />
        ) : (
          <PortalListPage onOpen={onOpen} onPortalsChanged={() => void reloadPortals()} />
        )}
      </main>
    </div>
  );
}
