import { existsSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react';

// 环境配置单一真源：config/environment 选中 config/environments/whotoken.<env>.conf。
// 直接读文件，保证不经 make、直接 cd frontend && pnpm dev 时也跟随同一套配置；
// 同名 shell 环境变量（make 会 export）优先级更高。
function readEnvFile(file: string): Record<string, string> {
  const values: Record<string, string> = {};
  if (!existsSync(file)) return values;
  for (const raw of readFileSync(file, 'utf8').split(/\r?\n/)) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    const matched = /^([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$/.exec(line);
    if (!matched) continue;
    values[matched[1]] = matched[2].replace(/\s+#.*$/, '').trim().replace(/^['"]|['"]$/g, '');
  }
  return values;
}

function configDir(): string {
  const candidates = [
    fileURLToPath(new URL('../config/', import.meta.url)),
    path.resolve(process.cwd(), '../config'),
    path.resolve(process.cwd(), 'config'),
  ];
  const found = candidates.find((dir) => existsSync(path.join(dir, 'environment')));
  if (!found) {
    throw new Error(`找不到环境选择文件 config/environment（已查找：${candidates.join('、')}）`);
  }
  return found;
}

const root = configDir();
const selector = readEnvFile(path.join(root, 'environment'));
const selected = process.env.WHOTOKEN_ENV || selector.WHOTOKEN_ENV || 'local';
if (!/^[A-Za-z0-9_-]+$/.test(selected)) {
  throw new Error(`非法环境名 ${selected}：只能包含字母、数字、下划线和连字符`);
}
const envFile = path.join(root, 'environments', `whotoken.${selected}.conf`);
const fileValues = readEnvFile(envFile);
if (!existsSync(envFile)) {
  throw new Error(`环境文件不存在: ${envFile}（检查 ${path.join(root, 'environment')} 里的 WHOTOKEN_ENV）`);
}

function setting(key: string): string {
  const value = process.env[key] || fileValues[key];
  if (!value) throw new Error(`${envFile} 缺少 ${key}`);
  return value;
}

function portNumber(key: string): number {
  const value = Number(setting(key));
  if (!Number.isInteger(value) || value <= 0 || value > 65535) {
    throw new Error(`${envFile} 的 ${key} 必须是 1-65535 的端口`);
  }
  return value;
}

const host = setting('WHOTOKEN_HOST');
const webHost = process.env.WHOTOKEN_WEB_HOST || fileValues.WHOTOKEN_WEB_HOST || host;
const backendTarget = process.env.WHOTOKEN_LISTEN
  ? `http://${process.env.WHOTOKEN_LISTEN}`
  : `http://${host}:${portNumber('WHOTOKEN_PORT')}`;

// 开发时 /whotoken/v1 与 /whotoken/healthz 原样代理到独立验真服务（后端同样挂在 /whotoken 基座）；
// 构建产物交给后端 go:embed 分发，生产同样由 /whotoken 基座提供。
// 单实例详情页是独立路径，dev server 也要兜底回 index.html。
const detailRouteFallback: Plugin = {
  name: 'whotoken-detail-route-fallback',
  configureServer(server) {
    server.middlewares.use((req, _res, next) => {
      const pathname = (req.url || '').split('?')[0];
      if (
        pathname === '/whotoken/login' ||
        pathname === '/whotoken/users' ||
        pathname === '/whotoken/portals' ||
        pathname.startsWith('/whotoken/portals/')
      ) {
        req.url = '/whotoken/index.html';
      }
      next();
    });
  },
};

export default defineConfig({
  plugins: [react(), detailRouteFallback],
  // 调试台统一挂在 /whotoken/ 下（开发 dev server 与后端 embed 产物一致）。
  base: '/whotoken/',
  server: {
    host: webHost,
    port: portNumber('WHOTOKEN_WEB_PORT'),
    proxy: {
      '/whotoken/v1': { target: backendTarget, changeOrigin: true },
      '/whotoken/healthz': { target: backendTarget, changeOrigin: true },
    },
  },
  build: {
    outDir: 'dist',
  },
});
