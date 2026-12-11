import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';

// 单元测试只跑纯逻辑与「渲染出的 HTML 结构」，默认 node 环境即可
// （用 react-dom/server 的 renderToStaticMarkup，不需要 jsdom）。
export default defineConfig({
  plugins: [react()],
  test: {
    environment: 'node',
    include: ['src/**/*.test.{ts,tsx}'],
  },
});
