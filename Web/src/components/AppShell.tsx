import { Link, NavLink, Outlet, useLocation } from 'react-router-dom';
import { useAuth } from '../auth/useAuth';
import { useMiniPlayerVisible, usePlayer } from '../player';
import { Icon, type IconName } from './Icon';
import { MiniPlayer } from './MiniPlayer';

interface NavItem {
  to: string;
  label: string;
  icon: IconName;
  /** 命中这些前缀就算当前 Tab（/ 会重定向到 /songs） */
  matches: string[];
  uploadOnly?: boolean;
}

const NAV_ITEMS: NavItem[] = [
  { to: '/songs', label: '媒体库', icon: 'library', matches: ['/songs', '/mv', '/'] },
  { to: '/playlists', label: '歌单', icon: 'playlist', matches: ['/playlists'] },
  { to: '/upload', label: '上传', icon: 'upload', matches: ['/upload'], uploadOnly: true },
  { to: '/me', label: '我的', icon: 'user', matches: ['/me', '/mine', '/history', '/lyrics'] },
];

/** 登录后的应用外壳：顶部品牌栏 + 导航（移动端固定底部 Tab）+ 全局迷你播放器。 */
export function AppShell() {
  const { me, canUpload, status } = useAuth();
  const isGuest = status === 'anonymous';
  const location = useLocation();
  const { current, mode, miniVideoOpen } = usePlayer();
  // 游客只保留「媒体库」，其余入口需要登录
  const items = isGuest
    ? NAV_ITEMS.filter((item) => item.to === '/songs')
    : NAV_ITEMS.filter((item) => !item.uploadOnly || canUpload);
  // 只有 MV（视频模式）才进入全屏式布局并隐藏全局品牌栏；
  // 歌曲播放页保留顶栏，与其它页面保持一致。
  const immersive = location.pathname.startsWith('/play/') && mode === 'video';
  const miniPlayer = useMiniPlayerVisible();
  // 视频小窗比音频条高，外壳要相应加大底部留白
  const miniVideo = miniPlayer && current != null && mode === 'video' && miniVideoOpen;
  const rootClass = ['app', miniPlayer ? 'app--mini' : '', miniVideo ? 'app--mini-video' : '']
    .filter(Boolean)
    .join(' ');

  const isActive = (item: NavItem) =>
    item.matches.some((prefix) =>
      prefix === '/'
        ? location.pathname === '/'
        : location.pathname === prefix || location.pathname.startsWith(`${prefix}/`),
    );

  return (
    <div className={rootClass}>
      <header className={immersive ? 'topbar topbar--hidden' : 'topbar'}>
        <Link to="/songs" className="brand" aria-label="回到媒体库">
          <span className="brand__mark" aria-hidden="true">
            ♫
          </span>
          <span className="brand__name">个人音乐站</span>
        </Link>
        {isGuest ? (
          <Link to="/login" className="btn btn--ghost btn--sm">
            登录
          </Link>
        ) : (
          <span className="topbar__user">{me?.display_name || me?.handle || ''}</span>
        )}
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
            className={`tabbar__link${isActive(item) ? ' is-active' : ''}`}
            aria-current={isActive(item) ? 'page' : undefined}
          >
            <Icon name={item.icon} size={21} />
            <span>{item.label}</span>
          </NavLink>
        ))}
      </nav>
    </div>
  );
}
