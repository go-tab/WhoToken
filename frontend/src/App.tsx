import { useEffect, useState } from 'react';
import PortalDetailPage from './PortalDetailPage';
import PortalListPage from './PortalListPage';
import './styles.css';

const BASE = '/whotoken/';

type Route = { page: 'list' } | { page: 'detail'; name: string };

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
  window.history.pushState(null, '', path);
  window.dispatchEvent(new Event('popstate'));
}

export default function App() {
  const [route, setRoute] = useState<Route>(readRoute);

  useEffect(() => {
    const onChange = () => setRoute(readRoute());
    window.addEventListener('popstate', onChange);
    return () => window.removeEventListener('popstate', onChange);
  }, []);

  if (route.page === 'detail') {
    return <PortalDetailPage portalName={route.name} onBack={() => go(BASE)} />;
  }
  return <PortalListPage onOpen={(name) => go(detailPath(name))} />;
}
