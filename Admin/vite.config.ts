import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

const apiProxy = {
  '/api': {
    target: 'http://127.0.0.1:8080',
    changeOrigin: true,
    // 不做 rewrite：后端路由本身就以 /api 开头
  },
};

// 管理后台独立构建：开发端口 5174，/api 原样代理到本地 Go 服务。
// 生产构建挂到 /admin/ 下，资源路径必须是 /admin/assets/...，
// 否则会和主站 PWA 的 /assets/... 撞车（后加载的一方会 404 或拿到对方的 HTML）。
export default defineConfig(({ command }) => ({
  base: command === 'build' ? '/admin/' : '/',
  plugins: [react()],
  server: {
    fs: { allow: ['.', '../Shared'] },
    port: 5174,
    strictPort: true,
    proxy: apiProxy,
  },
  preview: {
    port: 5174,
    proxy: apiProxy,
  },
  build: {
    outDir: 'dist',
    sourcemap: false,
  },
}));
