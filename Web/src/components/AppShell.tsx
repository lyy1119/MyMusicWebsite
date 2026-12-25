import { useEffect, useRef } from 'react';
import { Link, NavLink, Outlet, useLocation } from 'react-router-dom';
import { useAuth } from '../auth/useAuth';
import { useMiniPlayerVisible, usePlayer } from '../player';
import { Icon, type IconName } from './Icon';
import { VolumeControl } from './VolumeControl';
import { MiniPlayer } from './MiniPlayer';
import { DesktopLyricsBridge } from '../desktop/bridge';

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
  {
    to: '/me',
    label: '我的',
    icon: 'user',
    matches: ['/me', '/mine', '/history', '/lyrics', '/settings'],
  },
];

/**
 * 应用外壳。
 *
 * 两种样式都由用户偏好在「设置 → 个性化」里切换：
 * - 页面导航（nav_style）：classic = 顶栏右侧；dock = 底部泊靠胶囊
 * - 播放小组件（player_style）：classic = 贴底整条；dock = 悬浮胶囊
 *
 * 底部统一交给 .bottom-stack（fixed 于视口底部）承载：
 *   nav=dock + player=classic → 导航在上、播放条在下（贴最底）
 *   nav=dock + player=dock    → 播放胶囊在上、导航在最底部（旧样式）
 *   nav=classic               → 底部只剩播放组件
 */
export function AppShell() {
  const { me, canUpload, status, uiPrefs } = useAuth();
  const isGuest = status === 'anonymous';
  const location = useLocation();

  const loginState = { from: location.pathname + location.search };
  const items = isGuest ? [] : NAV_ITEMS.filter((item) => !item.uploadOnly || canUpload);
  const brand = (
    <>
      <span className="brand__mark" aria-hidden="true">♫</span>
      <span className="brand__name">个人音乐站</span>
    </>
  );

  const miniPlayer = useMiniPlayerVisible();
  const { current, mode, miniVideoOpen } = usePlayer();
  // 视频小窗比音频条高，外壳要相应加大底部留白
  const miniVideo = miniPlayer && current != null && mode === 'video' && miniVideoOpen;

  const { navStyle, playerStyle } = uiPrefs;
  const navDock = navStyle === 'dock';

  // 底部 dock（导航 dock + 迷你播放器）的实际高度写成 CSS 变量，
  // 让页面里相对固定的控件（如吸底操作条）能自动浮到它上方，
  // 可滚动内容也能据此留出底部安全间距
  const bottomStackRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    const el = bottomStackRef.current;
    if (!el) return;
    const apply = () => {
      const height = Math.round(el.getBoundingClientRect().height);
      document.documentElement.style.setProperty('--dock-h', `${height}px`);
    };
    apply();
    const observer = new ResizeObserver(apply);
    observer.observe(el);
    window.addEventListener('resize', apply);
    return () => {
      observer.disconnect();
      window.removeEventListener('resize', apply);
      document.documentElement.style.removeProperty('--dock-h');
    };
  }, [navDock, miniPlayer, miniVideo]);

  const rootClass = [
    'app',
    `nav--${navStyle}`,
    `player--${playerStyle}`,
    miniPlayer ? 'app--mini' : '',
    miniVideo ? 'app--mini-video' : '',
  ]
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

  const navLinks = items.map((item) => (
    <NavLink
      key={item.to}
      to={item.to}
      className={`${navDock ? 'docknav__link' : 'topnav__link'}${
        isActive(item) ? ' is-active' : ''
      }`}
      aria-current={isActive(item) ? 'page' : undefined}
      title={labelFor(item)}
    >
      <Icon name={item.icon} size={navDock ? 19 : 17} />
      <span className={navDock ? 'docknav__label' : 'topnav__label'}>{labelFor(item)}</span>
    </NavLink>
  ));

  return (
    <div className={rootClass}>
      <header className="topbar">
        {isGuest ? (
          <span className="brand">{brand}</span>
        ) : (
          <Link to="/songs" className="brand" aria-label="回到媒体库">{brand}</Link>
        )}

        <div className="topbar__right">
          {/* 音量按钮固定放顶栏右侧，不随导航样式变化；
              经典样式下位于导航左侧（更靠内） */}
          <VolumeControl />

          {!navDock && (
            <nav className="topnav" aria-label="主导航">
              {navLinks}
              {isGuest && (
                <Link to="/login" state={loginState} className="btn btn--ghost btn--sm topnav__login">
                  登录
                </Link>
              )}
            </nav>
          )}
        </div>
      </header>

      <main className="app-main">
        <Outlet />
      </main>

      {/* 桌面歌词桥接（Rainmeter）：与路由无关，应用打开期间常驻；不渲染 UI */}
      <DesktopLyricsBridge />

      {/* 底部区域：导航 dock 与迷你播放器按用户偏好组合 */}
      <div className={`bottom-stack${navDock ? ' bottom-stack--nav' : ''}`} ref={bottomStackRef}>
        {navDock && (
          <nav className="docknav" aria-label="主导航">
            {navLinks}
            {isGuest && (
              <Link to="/login" state={loginState} className="btn btn--ghost btn--sm docknav__login">
                登录
              </Link>
            )}
          </nav>
        )}
        <MiniPlayer />
      </div>
    </div>
  );
}
