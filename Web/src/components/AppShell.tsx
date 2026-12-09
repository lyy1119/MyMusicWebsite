import { NavLink, Outlet, Link, useLocation } from 'react-router-dom';
import { useAuth } from '../auth/useAuth';
import { useMiniPlayerVisible } from '../player';
import { Icon } from './Icon';
import { MiniPlayer } from './MiniPlayer';

interface NavItem {
  to: string;
  label: string;
  icon: 'library' | 'history' | 'upload' | 'user';
  end?: boolean;
  uploadOnly?: boolean;
}

const NAV_ITEMS: NavItem[] = [
  { to: '/', label: '资料库', icon: 'library', end: true },
  { to: '/history', label: '历史', icon: 'history' },
  { to: '/upload', label: '上传', icon: 'upload', uploadOnly: true },
  { to: '/me', label: '我的', icon: 'user' },
];

/** 登录后的应用外壳：顶部品牌栏 + 导航（移动端固定底部 Tab）+ 全局迷你播放器。 */
export function AppShell() {
  const { me, canUpload } = useAuth();
  const location = useLocation();
  const items = NAV_ITEMS.filter((item) => !item.uploadOnly || canUpload);
  // 播放页有自己的返回栏，隐藏全局品牌栏让内容更聚焦
  const immersive = location.pathname.startsWith('/play/');
  const miniPlayer = useMiniPlayerVisible();

  return (
    <div className={miniPlayer ? 'app app--mini' : 'app'}>
      <header className={immersive ? 'topbar topbar--hidden' : 'topbar'}>
        <Link to="/" className="brand" aria-label="回到资料库">
          <span className="brand__mark" aria-hidden="true">
            ♫
          </span>
          <span className="brand__name">个人音乐站</span>
        </Link>
        <span className="topbar__user">{me?.display_name || me?.handle || ''}</span>
      </header>

      <main className="app-main">
        <Outlet />
      </main>

      {/* 迷你播放器固定在外壳里（不属于任何页面），离开播放页后依然在放 */}
      <MiniPlayer />

      <nav className="tabbar" aria-label="主导航">
        {items.map((item) => (
          <NavLink
            key={item.to}
            to={item.to}
            end={item.end}
            className={({ isActive }) => `tabbar__link${isActive ? ' is-active' : ''}`}
          >
            <Icon name={item.icon} size={21} />
            <span>{item.label}</span>
          </NavLink>
        ))}
      </nav>
    </div>
  );
}
