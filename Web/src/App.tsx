import { lazy, Suspense, useEffect } from 'react';
import { BrowserRouter, Navigate, Route, Routes, useLocation } from 'react-router-dom';
import { AuthProvider } from './auth/AuthProvider';
import { RequireAuth } from './auth/RequireAuth';
import { AppShell } from './components/AppShell';
import { Loading } from './components/Feedback';
import { NotFoundPage } from './pages/NotFoundPage';

// 按路由拆分：首屏只加载媒体库，播放器/上传（tus）等按需加载
const LibraryPage = lazy(() => import('./pages/LibraryPage').then((m) => ({ default: m.LibraryPage })));
const PlayPage = lazy(() => import('./pages/PlayPage').then((m) => ({ default: m.PlayPage })));
const HistoryPage = lazy(() => import('./pages/HistoryPage').then((m) => ({ default: m.HistoryPage })));
const UploadPage = lazy(() => import('./pages/UploadPage').then((m) => ({ default: m.UploadPage })));
const MePage = lazy(() => import('./pages/MePage').then((m) => ({ default: m.MePage })));
const SettingsPage = lazy(() =>
  import('./pages/SettingsPage').then((m) => ({ default: m.SettingsPage })),
);
const MinePage = lazy(() => import('./pages/MinePage').then((m) => ({ default: m.MinePage })));
const PlaylistsPage = lazy(() =>
  import('./pages/PlaylistsPage').then((m) => ({ default: m.PlaylistsPage })),
);
const PlaylistDetailPage = lazy(() =>
  import('./pages/PlaylistDetailPage').then((m) => ({ default: m.PlaylistDetailPage })),
);
const EntryDetailPage = lazy(() =>
  import('./pages/EntryDetailPage').then((m) => ({ default: m.EntryDetailPage })),
);
const EntryEditPage = lazy(() =>
  import('./pages/EntryEditPage').then((m) => ({ default: m.EntryEditPage })),
);
const LyricsPage = lazy(() =>
  import('./pages/LyricsPage').then((m) => ({ default: m.LyricsPage })),
);
const LoginPage = lazy(() => import('./pages/LoginPage').then((m) => ({ default: m.LoginPage })));
const RegisterPage = lazy(() =>
  import('./pages/RegisterPage').then((m) => ({ default: m.RegisterPage })),
);

/** 路由切换回到顶部。 */
function ScrollToTop() {
  const { pathname } = useLocation();
  useEffect(() => {
    window.scrollTo({ top: 0, behavior: 'auto' });
  }, [pathname]);
  return null;
}

function RouteFallback() {
  return (
    <div className="page">
      <Loading label="加载中…" />
    </div>
  );
}

export function App() {
  return (
    <BrowserRouter>
      <AuthProvider>
        <ScrollToTop />
        <Suspense fallback={<RouteFallback />}>
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/register" element={<RegisterPage />} />
            {/* 分享链接：游客也能进入，能否看到由服务端按可见性判定 */}
            <Route element={<AppShell />}>
              <Route path="play/:id" element={<PlayPage />} />
            </Route>
            <Route element={<RequireAuth />}>
              {/* 已安装 PWA 的 start_url 是 /：重定向到歌曲列表，保持兼容 */}
              <Route index element={<Navigate to="/songs" replace />} />
              <Route path="songs" element={<LibraryPage kind="song" />} />
              <Route path="mv" element={<LibraryPage kind="mv" />} />
              <Route path="entry/:id" element={<EntryDetailPage />} />
              <Route path="entry/:id/edit" element={<EntryEditPage />} />
              <Route path="lyrics" element={<LyricsPage />} />
              <Route path="playlists" element={<PlaylistsPage />} />
              <Route path="playlists/:id" element={<PlaylistDetailPage />} />
              <Route path="history" element={<HistoryPage />} />
              <Route path="mine" element={<MinePage />} />
              <Route path="upload" element={<UploadPage />} />
              <Route path="me" element={<MePage />} />
              <Route path="settings" element={<SettingsPage />} />
              <Route path="*" element={<NotFoundPage />} />
            </Route>
          </Routes>
        </Suspense>
      </AuthProvider>
    </BrowserRouter>
  );
}
