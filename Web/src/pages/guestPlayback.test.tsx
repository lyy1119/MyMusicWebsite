import { renderToStaticMarkup } from 'react-dom/server';
import { MemoryRouter, Routes, Route } from 'react-router-dom';
import { expect, it, vi } from 'vitest';
import { RequireAuth } from '../auth/RequireAuth';
import { PlayPage } from './PlayPage';

const state = vi.hoisted(() => ({
  status: 'anonymous', failure: 0, entryId: 'song',
}));
vi.mock('../auth/useAuth', () => ({
  useAuth: () => ({ status: state.status, me: null, uiPrefs: {} }),
}));
vi.mock('../player', () => ({
  usePlayer: () => ({ queue: [], index: -1, repeatMode: 'all' }),
  useVideoSlot: () => null, useMiniPlayerVisible: () => false,
  qualityOptions: () => [], defaultMode: () => 'audio', playerTrackFromEntry: vi.fn(),
  REPEAT_LABELS: { all: '循环' },
}));
vi.mock('../components/MiniPlayer', () => ({ MiniPlayer: () => null }));
vi.mock('../components/VolumeControl', () => ({ VolumeControl: () => null }));
vi.mock('../desktop/bridge', () => ({ DesktopLyricsBridge: () => null }));
vi.mock('../hooks/usePlaybackRoute', () => ({
  usePlaybackRoute: () => ({
    entry: state.failure ? null : {
      id: 'song', kind: 'song', title: '公开歌曲', visibility: 'global', qualities: [], relations: [],
    },
    error: state.failure ? { entryId: state.entryId, status: state.failure, message: '请求失败' } : null,
    loading: false,
  }),
}));

function render(status: string, failure = 0, entryId = 'song') {
  Object.assign(state, { status, failure, entryId });
  return renderToStaticMarkup(
    <MemoryRouter initialEntries={['/play/song?t=10']}>
      <Routes>
        <Route element={<RequireAuth allowGuest />}>
          <Route path="/play/:id" element={<PlayPage />} />
        </Route>
      </Routes>
    </MemoryRouter>,
  );
}

it('会话恢复时只显示等待状态', () => {
  const html = render('loading', 401);
  expect(html).toContain('正在恢复登录状态');
  expect(html).not.toContain('需要登录后查看');
});

it('公开歌曲可播放，游客没有详情与媒体库入口', () => {
  const html = render('anonymous');
  expect(html).toContain('公开歌曲');
  expect(html).not.toContain('href="/entry/');
  expect(html).not.toContain('href="/songs"');
  expect(html).toContain('href="/login"');
  expect(render('authenticated')).toContain('href="/entry/song"');
});

it('只对当前作品的匿名 401 提示登录', () => {
  expect(render('anonymous', 401)).toContain('需要登录后查看');
  expect(render('anonymous', 401, 'previous')).toContain('正在加载作品');
  for (const status of [403, 404, 500]) {
    expect(render('anonymous', status)).toContain('无法播放');
  }
  expect(render('authenticated', 403)).not.toContain('需要登录后查看');
});
