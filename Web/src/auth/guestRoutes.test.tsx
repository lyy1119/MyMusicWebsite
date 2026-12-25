import type { ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import { App } from '../App';

const route = vi.hoisted(() => ({ path: '/' }));
vi.mock('react-router-dom', async (importOriginal) => {
  const router = await importOriginal<typeof import('react-router-dom')>();
  return {
    ...router,
    BrowserRouter: ({ children }: { children: ReactNode }) => (
      <router.MemoryRouter initialEntries={[route.path]}>{children}</router.MemoryRouter>
    ),
    // 服务端渲染不会执行导航副作用，直接检查跳转目标和回跳地址。
    Navigate: ({ to, state }: { to: string; state?: { from?: string } }) => (
      <span>{to}|{state?.from}</span>
    ),
  };
});
vi.mock('./AuthProvider', () => ({ AuthProvider: ({ children }: { children: ReactNode }) => children }));
vi.mock('./useAuth', () => ({ useAuth: () => ({ status: 'anonymous' }) }));
vi.mock('../components/AppShell', () => ({ AppShell: () => <span>play-shell</span> }));

it.each([
  '/', '/entry/e1', '/entry/e1?tab=info', '/entry/e1/edit', '/songs', '/mv', '/lyrics',
  '/history', '/mine', '/me', '/settings', '/upload', '/playlists', '/playlists/p1',
])('游客直达 %s 需要登录并保留回跳地址', (path) => {
  route.path = path;
  expect(renderToStaticMarkup(<App />)).toContain('/login|' + path + '</span>');
});

it('游客可直达播放页', () => {
  route.path = '/play/e1';
  expect(renderToStaticMarkup(<App />)).toContain('play-shell');
});
