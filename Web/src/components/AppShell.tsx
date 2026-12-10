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

/**
 * 应用外壳：顶部品牌栏 + 导航（在顶栏右侧，无胶囊底色）+ 全局迷你播放器。
 * 导航固定在顶部，页面底部只留迷你播放器。
 */
export function AppShell() {
  const { me, canUpload, status } = useAuth();
  const isGuest = status === 'anonymous';
  const location = useLocation();

  // 游客只保留「媒体库」，其余入口需要登录
  const items = isGuest
    ? NAV_ITEMS.filter((item) => item.to === '/songs')
    : NAV_ITEMS.filter((item) => !item.uploadOnly || canUpload);

  const miniPlayer = useMiniPlayerVisible();
  const { current, mode, miniVideoOpen } = usePlayer();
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

  // 「我的」这一项显示用户昵称（没有昵称时退回 ID）
  const labelFor = (item: NavItem) =>
    item.to === '/me' ? me?.display_name || me?.handle || item.label : item.label;

  return (
    <div className={rootClass}>
      <header className="topbar">
        <Link to="/songs" className="brand" aria-label="回到媒体库">
          <span className="brand__mark" aria-hidden="true">
            ♫
          </span>
          <span className="brand__name">个人音乐站</span>
        </Link>

        <nav className="topnav" aria-label="主导航">
          {items.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              className={`topnav__link${isActive(item) ? ' is-active' : ''}`}
              aria-current={isActive(item) ? 'page' : undefined}
              title={labelFor(item)}
            >
              <Icon name={item.icon} size={17} />
              <span className="topnav__label">{labelFor(item)}</span>
            </NavLink>
          ))}
          {isGuest && (
            <Link to="/login" className="btn btn--ghost btn--sm topnav__login">
              登录
            </Link>
          )}
        </nav>
      </header>

      <main className="app-main">
        <Outlet />
      </main>

      {/* 迷你播放器固定在外壳里（不属于任何页面），离开播放页后依然在放 */}
      <MiniPlayer />
    </div>
  );
}
