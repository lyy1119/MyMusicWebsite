import { Navigate, useLocation } from 'react-router-dom';
import { useAuth } from '../auth/useAuth';
import { AppShell } from '../components/AppShell';

// 所有业务页先恢复会话。只有播放路由显式允许游客进入。
export function RequireAuth({ allowGuest = false }: { allowGuest?: boolean }) {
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

  if (status === 'anonymous' && !allowGuest) {
    const from = `${location.pathname}${location.search}`;
    return <Navigate to="/login" replace state={{ from }} />;
  }

  return <AppShell />;
}
