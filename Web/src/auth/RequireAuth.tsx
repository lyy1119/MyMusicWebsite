import { Navigate, useLocation } from 'react-router-dom';
import { useAuth } from '../auth/useAuth';
import { AppShell } from '../components/AppShell';

/** 路由守卫：未登录跳 /login，并把来源记在 location.state.from。 */
export function RequireAuth() {
  const { status } = useAuth();
  const location = useLocation();

  if (status === 'loading') {
    return (
      <div className="boot" role="status" aria-live="polite">
        <span className="boot__mark" aria-hidden="true">
          ♫
        </span>
        <span className="spinner" aria-hidden="true" />
        <p>正在恢复登录状态…</p>
      </div>
    );
  }

  if (status === 'anonymous') {
    const from = `${location.pathname}${location.search}`;
    return <Navigate to="/login" replace state={{ from }} />;
  }

  return <AppShell />;
}
