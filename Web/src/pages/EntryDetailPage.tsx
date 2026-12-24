import { useEffect, useMemo, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { getEntry } from '../api/entries';
import type { MediaEntry, PlayLocationState } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { AddToPlaylistDialog } from '../components/AddToPlaylistDialog';
import { availableDownloads } from '../utils/qualities';
import { DownloadDialog } from '../components/DownloadDialog';
import { LinkedMvPicker } from '../components/LinkedMvPicker';
import { Cover } from '../components/Cover';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { requestPlayIntent } from '../player';
import { Icon } from '../components/Icon';
import { ShareButton } from '../components/ShareButton';
import { formatDuration, kindLabel, qualityLabel } from '../utils/format';
import { coverUrl } from '../utils/media';
import { getErrorMessage } from '../utils/problem';
import { toPlayQueue } from '../utils/queue';
import { useGoBack } from '../utils/navigation';
import { usePageMeta } from '../utils/meta';

/**
 * 条目详情页：点卡片先到这里，再决定播放 / 看 MV / 编辑。
 * 展示大封面、元数据、歌词与关联状态；操作按钮按权限显示。
 */
export function EntryDetailPage() {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const { me } = useAuth();

  const [entry, setEntry] = useState<MediaEntry | null>(null);
  const [linked, setLinked] = useState<MediaEntry | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [reloadToken] = useState(0);
  const [adding, setAdding] = useState(false);
  const [downloading, setDownloading] = useState(false);
  const [mvPickerOpen, setMvPickerOpen] = useState(false);


  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    setLinked(null);
    getEntry(id)
      .then((data) => {
        if (cancelled) return;
        setEntry(data);

        // 歌曲的 MV 列表已经随条目返回（linked_mvs），这里只需要给 MV 取所属歌曲
        const linkedId = (data.kind === 'mv' ? data.linked_audio_id : null) ?? '';
        if (!linkedId) return;
        getEntry(linkedId)
          .then((partner) => {
            if (!cancelled) setLinked(partner);
          })
          .catch(() => undefined); // 关联条目取不到不影响主信息
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setEntry(null);
        setError(getErrorMessage(err, '作品加载失败'));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [id, reloadToken]);

  const queue = useMemo(() => (entry ? toPlayQueue([entry]) : []), [entry]);

  // 页面元数据：标题/描述/封面（服务端首屏已注入，这里负责站内跳转后的更新）
  usePageMeta(
    entry
      ? {
          title: entry.artist
            ? `${entry.title} · ${entry.artist} - 个人音乐站`
            : `${entry.title} - 个人音乐站`,
          description:
            [entry.title, entry.artist, entry.album ? `专辑《${entry.album}》` : '']
              .filter(Boolean)
              .join(' · ') + '｜个人音乐站',
          image: coverUrl(entry.id, 'large'),
          type: entry.kind === 'mv' ? 'video.other' : 'music.song',
        }
      : { title: '作品详情 - 个人音乐站' },
  );
  // 返回：优先浏览器历史，没有历史时按条目类型回到对应媒体库
  const goBack = useGoBack(entry?.kind === 'mv' ? '/mv' : '/songs');

  if (loading && !entry) {
    return (
      <section className="page">
        <div className="player__topbar">
          <button type="button" className="icon-btn" aria-label="返回上一页" onClick={goBack}>
            <Icon name="chevron-left" size={20} />
          </button>
        </div>
        <Loading label="正在加载作品…" />
      </section>
    );
  }

  if (!entry) {
    return (
      <section className="page">
        <div className="player__topbar">
          <button type="button" className="icon-btn" aria-label="返回上一页" onClick={goBack}>
            <Icon name="chevron-left" size={20} />
          </button>
        </div>
        <ErrorBanner message={error ?? '作品不存在'} />
        <EmptyState
          title="无法打开作品"
          description="条目可能已被删除，或你没有访问权限。"
          action={
            <Link to="/songs" className="btn btn--primary">
              返回媒体库
            </Link>
          }
        />
      </section>
    );
  }

  const downloads = availableDownloads(entry, me);
  const canEdit = me != null && (me.role === 'admin' || me.id === entry.owner_id);
  const lyricsLabel = entry.lyrics
    ? `已挂载《${entry.lyrics.name}》`
    : entry.lyrics_file_id
      ? '已挂载'
      : '未挂载';
  const playState: PlayLocationState = { queue, index: 0, source: 'global' };

  /** 点「看 MV」：只挂了一个直接跳，挂了多个先弹窗选。 */
  function openLinkedMv() {
    const mvs = entry?.linked_mvs ?? [];
    if (mvs.length === 0) {
      if (entry?.linked_mv_id) {
        requestPlayIntent(entry.linked_mv_id);
        navigate(`/play/${entry.linked_mv_id}`, { state: playState });
      }
      return;
    }
    if (mvs.length === 1) {
      requestPlayIntent(mvs[0].id);
      navigate(`/play/${mvs[0].id}`, { state: playState });
      return;
    }
    setMvPickerOpen(true);
  }

  /** 换源：上传新文件 → 替换条目的源文件关联；不排队转码，也不受「自动转码」开关影响 */
  return (
    <section className="page">
      <div className="player__topbar">
        <button type="button" className="icon-btn" aria-label="返回上一页" onClick={goBack}>
          <Icon name="chevron-left" size={20} />
        </button>
        <span className="icon-btn icon-btn--ghost" aria-hidden="true">
          {kindLabel(entry.kind)}
        </span>
      </div>

      <article className="entry-detail">
        <Cover entryId={entry.id} title={entry.title} className="entry-detail__cover" eager />
        <div className="entry-detail__info">
          <h1 className="entry-detail__title">{entry.title}</h1>
          <p className="entry-detail__sub">
            {entry.artist || '未知艺术家'}
            {entry.album ? ` · ${entry.album}` : ''}
          </p>
          <div className="player__tags entry-detail__tags">
            {entry.kind === 'mv' && <span className="tag tag--accent">MV</span>}
            {entry.visibility === 'shared' && <span className="tag">仅用户</span>}
            {entry.qualities.map((item) => (
              <span key={item} className="tag">
                {qualityLabel(item)}
              </span>
            ))}
            {entry.release_year ? <span className="muted">{entry.release_year}</span> : null}
          </div>
        </div>
      </article>

      <div className="entry-detail__actions">
        <Link
          to={`/play/${entry.id}`}
          state={playState}
          className="btn btn--primary"
          onClick={() => requestPlayIntent(entry.id)}
        >
          <Icon name="play" size={16} filled /> 播放
        </Link>
        {entry.kind === 'song' && ((entry.linked_mvs?.length ?? 0) > 0 || entry.linked_mv_id) && (
          <button type="button" className="btn btn--ghost" onClick={openLinkedMv}>
            <Icon name="video" size={16} /> 看 MV
          </button>
        )}
        <button type="button" className="btn btn--ghost" onClick={() => setAdding(true)}>
          <Icon name="plus" size={16} /> 加入歌单
        </button>
        {downloads.length > 0 && (
          <button type="button" className="btn btn--ghost" onClick={() => setDownloading(true)}>
            <Icon name="download" size={16} /> 下载
          </button>
        )}
        <span className="btn btn--ghost entry-detail__share">
          <ShareButton entryId={entry.id} visibility={entry.visibility} />
        </span>
        {canEdit && (
          <button type="button" className="btn btn--ghost" onClick={() => navigate(`/entry/${entry.id}/edit`)}>
            <Icon name="edit" size={16} /> 编辑
          </button>
        )}
      </div>

      {error && <ErrorBanner message={error} />}

      <article className="panel">
        <h2 className="panel__title">作品信息</h2>
        <dl className="kv">
          <div className="kv__row">
            <dt>类型</dt>
            <dd>{kindLabel(entry.kind)}</dd>
          </div>
          <div className="kv__row">
            <dt>专辑</dt>
            <dd>{entry.album || '—'}</dd>
          </div>
          <div className="kv__row">
            <dt>流派</dt>
            <dd>{entry.genre || '—'}</dd>
          </div>
          <div className="kv__row">
            <dt>年份</dt>
            <dd>{entry.release_year ?? '—'}</dd>
          </div>
          <div className="kv__row">
            <dt>时长</dt>
            <dd>{formatDuration(entry.duration_ms)}</dd>
          </div>
          <div className="kv__row">
            <dt>{entry.kind === 'mv' ? '画质' : '音质'}</dt>
            <dd>
              {entry.kind === 'mv'
                ? entry.video_label ?? '—'
                : entry.qualities.length > 0
                  ? entry.qualities.map((q) => qualityLabel(q)).join(' / ')
                  : '—'}
            </dd>
          </div>
          <div className="kv__row">
            <dt>歌词</dt>
            <dd>{lyricsLabel}</dd>
          </div>
          <div className="kv__row">
            <dt>播放次数</dt>
            <dd>{entry.play_count}</dd>
          </div>
        </dl>
      </article>

      {(entry.kind === 'song' ? (entry.linked_mvs?.length ?? 0) > 0 : linked != null) && (
        <article className="panel">
          <h2 className="panel__title">
            {entry.kind === 'song' ? '关联 MV' : '关联歌曲'}
            {entry.kind === 'song' && entry.linked_mvs ? `（${entry.linked_mvs.length}）` : ''}
          </h2>
          <ul className="row-list">
            {entry.kind === 'song'
              ? (entry.linked_mvs ?? []).map((mv) => (
                  <li key={mv.id} className="song-row">
                    <Link to={`/entry/${mv.id}`} className="song-row__main">
                      <Cover
                        entryId={mv.id}
                        title={mv.title}
                        size="small"
                        className="song-row__cover"
                      />
                      <span className="song-row__body">
                        <span className="song-row__title">{mv.title}</span>
                        <span className="song-row__sub">{mv.artist || '未知艺术家'}</span>
                        <span className="song-row__meta">
                          <span className="tag tag--accent">MV</span>
                          {mv.video_label && <span className="tag">{mv.video_label}</span>}
                          <span className="muted">{formatDuration(mv.duration_ms)}</span>
                        </span>
                      </span>
                      <Icon name="chevron-left" size={16} className="link-row__arrow" />
                    </Link>
                  </li>
                ))
              : linked && (
                  <li className="song-row">
                    <Link to={`/entry/${linked.id}`} className="song-row__main">
                      <Cover
                        entryId={linked.id}
                        title={linked.title}
                        size="small"
                        className="song-row__cover"
                      />
                      <span className="song-row__body">
                        <span className="song-row__title">{linked.title}</span>
                        <span className="song-row__sub">{linked.artist || '未知艺术家'}</span>
                        <span className="song-row__meta">
                          <span className={`tag${linked.kind === 'mv' ? ' tag--accent' : ''}`}>
                            {kindLabel(linked.kind)}
                          </span>
                          <span className="muted">{formatDuration(linked.duration_ms)}</span>
                        </span>
                      </span>
                      <Icon name="chevron-left" size={16} className="link-row__arrow" />
                    </Link>
                  </li>
                )}
          </ul>
        </article>
      )}

      {entry.description && (
        <article className="panel">
          <h2 className="panel__title">简介</h2>
          <p className="entry-detail__desc">{entry.description}</p>
        </article>
      )}

      {mvPickerOpen && (entry.linked_mvs?.length ?? 0) > 1 && (
        <LinkedMvPicker
          items={entry.linked_mvs ?? []}
          onClose={() => setMvPickerOpen(false)}
          onPick={(mvId) => {
            setMvPickerOpen(false);
            requestPlayIntent(mvId);
            navigate(`/play/${mvId}`, { state: playState });
          }}
        />
      )}

      {downloading && downloads.length > 0 && (
        <DownloadDialog
          entryId={entry.id}
          title={entry.title}
          artist={entry.artist}
          options={downloads}
          hasCover={entry.has_cover !== false}
          lyricsId={entry.lyrics?.id ?? null}
          onClose={() => setDownloading(false)}
        />
      )}

      {adding && <AddToPlaylistDialog entry={entry} onClose={() => setAdding(false)} />}
    </section>
  );
}
