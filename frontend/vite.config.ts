import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// 开发时 /v1 与 /healthz 代理到独立验真服务；构建产物交给后端 go:embed 分发。
export default defineConfig({
  plugins: [react()],
  server: {
    host: '127.0.0.1',
    port: 5180,
    proxy: {
      '/v1': { target: 'http://127.0.0.1:19080', changeOrigin: true },
      '/healthz': { target: 'http://127.0.0.1:19080', changeOrigin: true },
    },
  },
  build: {
    outDir: 'dist',
  },
});
