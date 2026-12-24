import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { VitePWA } from 'vite-plugin-pwa';

const apiProxy = {
  '/api': {
    target: 'http://127.0.0.1:8080',
    changeOrigin: true,
    // 后端路由本身以 /api 开头，不做 rewrite
  },
};

export default defineConfig({
  base: '/',
  plugins: [
    react(),
    VitePWA({
      registerType: 'autoUpdate',
      injectRegister: 'auto',
      includeAssets: ['favicon.svg', 'icons/icon-192.png', 'icons/icon-512.png', 'icons/icon-maskable-512.png'],
      manifest: {
        id: '/',
        name: '个人音乐站',
        short_name: '音乐站',
        description: '个人音乐收藏、收听与上传：资料库、播放、历史与配额管理',
        lang: 'zh-CN',
        dir: 'ltr',
        start_url: '/',
        scope: '/',
        display: 'standalone',
        orientation: 'portrait',
        theme_color: '#14121f',
        background_color: '#14121f',
        categories: ['music', 'entertainment'],
        icons: [
          { src: '/icons/icon-192.png', sizes: '192x192', type: 'image/png', purpose: 'any' },
          { src: '/icons/icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'any' },
          { src: '/icons/icon-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
        ],
      },
      workbox: {
        globPatterns: ['**/*.{js,css,html,svg,png,ico,woff2}'],
        navigateFallback: '/index.html',
        // 不要把 /api 请求吞进导航回退，否则接口 404 会返回 index.html；
        // /admin/* 属于管理控制台（另一个应用），也绝不能回退成主站首页。
        navigateFallbackDenylist: [/^\/api\//, /^\/admin/],
        cleanupOutdatedCaches: true,
        clientsClaim: true,
        skipWaiting: true,
        runtimeCaching: [
          {
            // 封面小图/大图：网络优先，弱网时回退缓存
            urlPattern: /\/api\/media\/entries\/[^/]+\/cover(\?.*)?$/,
            handler: 'NetworkFirst',
            options: {
              cacheName: 'media-cover',
              networkTimeoutSeconds: 4,
              expiration: { maxEntries: 200, maxAgeSeconds: 7 * 24 * 60 * 60 },
              cacheableResponse: { statuses: [200] },
            },
          },
          {
            // 歌词文本：小文件，网络优先
            urlPattern: /\/api\/media\/entries\/[^/]+\/lyrics(\?.*)?$/,
            handler: 'NetworkFirst',
            options: {
              cacheName: 'media-lyrics',
              networkTimeoutSeconds: 4,
              expiration: { maxEntries: 100, maxAgeSeconds: 7 * 24 * 60 * 60 },
              cacheableResponse: { statuses: [200] },
            },
          },
          {
            // 音频/视频流体积大且支持 Range，绝不进缓存
            urlPattern: /\/api\/media\/entries\/[^/]+\/stream(\?.*)?$/,
            handler: 'NetworkOnly',
          },
          {
            // 上传会话同样不缓存
            urlPattern: /\/api\/media\/uploads(\/.*)?$/,
            handler: 'NetworkOnly',
          },
        ],
      },
    }),
  ],
  server: {
    fs: { allow: ['.', '../Shared'] },
    port: 5173,
    strictPort: true,
    proxy: apiProxy,
  },
  preview: {
    port: 5173,
    proxy: apiProxy,
  },
  build: {
    outDir: 'dist',
    sourcemap: false,
    target: 'es2020',
  },
});
