import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './App';
import { ErrorBoundary } from './components/ErrorBoundary';
import { initTheme } from './theme/theme';
import './theme/theme.css';
import './styles.css';

// 首屏即应用主题，避免亮/暗切换闪烁
initTheme();

const container = document.getElementById('root');
if (!container) throw new Error('找不到 #root 挂载点');

// 部署后旧页面引用的 chunk 可能已被替换：Vite 会派发该事件，
// 这里直接重载拿到最新资源，避免白屏。
// 用 sessionStorage 限流，防止极端情况下无限刷新。
window.addEventListener('vite:preloadError', (event) => {
  event.preventDefault();
  try {
    const last = Number(sessionStorage.getItem('pmusic_preload_reload') ?? 0);
    if (Date.now() - last < 10_000) return;
    sessionStorage.setItem('pmusic_preload_reload', String(Date.now()));
  } catch {
    // 隐私模式忽略
  }
  window.location.reload();
});

createRoot(container).render(
  <StrictMode>
    <ErrorBoundary>
      <App />
    </ErrorBoundary>
  </StrictMode>,
);
