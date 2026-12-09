/**
 * 后端（internal/api/server.go）默认把管理后台挂在 /admin/ 下；
 * 同时也要支持将 dist 直接部署在站点根路径或 Vite 开发服务器根路径。
 * 这里按当前 URL 自动识别路由 basename。
 */
const ADMIN_BASE = '/admin';

export function detectBasename(): string {
  if (typeof window === 'undefined') return '';
  const { pathname } = window.location;
  return pathname === ADMIN_BASE || pathname.startsWith(`${ADMIN_BASE}/`) ? ADMIN_BASE : '';
}

/** 登录页的完整路径（兼容 /admin/ 子路径部署）。 */
export function loginUrl(): string {
  return `${detectBasename()}/login` || '/login';
}

/** 去掉部署前缀，得到路由内部使用的 pathname。 */
export function stripBasename(pathname: string): string {
  const basename = detectBasename();
  if (!basename) return pathname || '/';
  if (pathname === basename) return '/';
  if (pathname.startsWith(`${basename}/`)) {
    return pathname.slice(basename.length) || '/';
  }
  return pathname || '/';
}
