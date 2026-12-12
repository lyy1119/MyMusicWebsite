import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Link } from 'react-router-dom';
import { createLyric, deleteLyric, listLyrics, updateLyric } from '../api/lyrics';
import type { Lyric, LyricEncoding, LyricVisibility } from '../api/types';
import { uploadDirect } from '../api/upload';
import { useAuth } from '../auth/useAuth';
import { EmptyState, ErrorBanner, Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { ConfirmDialog, Modal } from '../components/Modal';
import { formatBytes, formatDateTime } from '../utils/format';
import { lyricDownloadUrl } from '../utils/media';
import { getErrorMessage } from '../utils/problem';

const PAGE_SIZE = 20;
const LYRIC_EXT = ['lrc', 'txt'];

const VISIBILITY_OPTIONS: { value: LyricVisibility; label: string; hint: string }[] = [
  { value: 'private', label: '仅自己', hint: '只有你自己能在编辑条目时挂上' },
  { value: 'public', label: '公开', hint: '所有登录用户在编辑条目时都能选到' },
];

const ENCODING_OPTIONS = [
  { value: 'auto', label: '自动判断', hint: '推荐' },
  { value: 'utf-8', label: 'UTF-8', hint: '常见' },
  { value: 'gb18030', label: 'GB2312 / GBK', hint: '简体老编码' },
  { value: 'big5', label: 'Big5', hint: '繁体' },
  { value: 'utf-16le', label: 'UTF-16 LE', hint: '带 BOM' },
  { value: 'utf-16be', label: 'UTF-16 BE', hint: '带 BOM' },
] as const;

function encodingLabel(encoding: string): string {
  const found = ENCODING_OPTIONS.find((option) => option.value === encoding);
  return found ? found.label : encoding;
}

function visibilityLabel(visibility: LyricVisibility): string {
  return visibility === 'public' ? '公开' : '仅自己';
}

interface LyricEditDialogProps {
  lyric: Lyric;
  onClose: () => void;
  onSaved: (lyric: Lyric) => void;
}

/** 歌词行内改名称 / 可见性 / 编码（只有 owner 或管理员能进来）。 */
function LyricEditDialog({ lyric, onClose, onSaved }: LyricEditDialogProps) {
  const [name, setName] = useState(lyric.name);
  const [visibility, setVisibility] = useState<LyricVisibility>(lyric.visibility);
  const [encoding, setEncoding] = useState<string>(lyric.encoding ?? 'auto');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (saving) return;
    const next = name.trim();
    if (!next) {
      setError('名称不能为空');
      return;
    }
    setSaving(true);
    setError(null);
    try {
      const updated = await updateLyric(lyric.id, {
        name: next,
        visibility,
        encoding: encoding as LyricEncoding,
      });
      onSaved(updated);
      onClose();
    } catch (err) {
      setError(getErrorMessage(err, '保存失败'));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Modal
      title="编辑歌词"
      onClose={onClose}
      busy={saving}
      footer={
        <>
          <button type="button" className="btn btn--ghost" onClick={onClose} disabled={saving}>
            取消
          </button>
          <button
            type="submit"
            form="lyric-edit-form"
            className="btn btn--primary"
            disabled={saving}
          >
            {saving ? '保存中…' : '保存'}
          </button>
        </>
      }
    >
      <form className="form" id="lyric-edit-form" onSubmit={handleSubmit}>
        <label className="field">
          <span className="field__label">名称</span>
          <input
            className="input"
            value={name}
            maxLength={200}
            onChange={(event) => setName(event.target.value)}
            disabled={saving}
            required
          />
        </label>
        <label className="field">
          <span className="field__label">可见性</span>
          <select
            className="select select--block"
            value={visibility}
            onChange={(event) => setVisibility(event.target.value as LyricVisibility)}
            disabled={saving}
          >
            {VISIBILITY_OPTIONS.map((option) => (
              <option key={option.value} value={option.value}>
                {option.label} · {option.hint}
              </option>
            ))}
          </select>
        </label>

        <label className="field">
          <span className="field__label">编码</span>
          <select
            className="select select--block"
            value={encoding}
            onChange={(event) => setEncoding(event.target.value)}
            disabled={saving}
          >
            {ENCODING_OPTIONS.map((option) => (
              <option key={option.value} value={option.value}>
                {option.label} · {option.hint}
              </option>
            ))}
          </select>
          <span className="field__hint">乱码时改这里；「自动判断」会识别 GB2312/GBK 并转成 UTF-8 显示</span>
        </label>
        {error && <p className="form__error">{error}</p>}
      </form>
    </Modal>
  );
}

/**
 * 歌词库：上传 .lrc / .txt 登记、搜索、「只看我的」、分页、改名 / 改可见性 / 删除。
 * 上传先走 POST /media/upload 拿 file_id，再 POST /lyrics 登记。
 */
export function LyricsPage() {
  const { me, canUpload } = useAuth();
  const myId = me?.id ?? '';
  const isAdmin = me?.role === 'admin';

  const [items, setItems] = useState<Lyric[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [q, setQ] = useState('');
  const [debouncedQ, setDebouncedQ] = useState('');
  const [mineOnly, setMineOnly] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [reloadToken, setReloadToken] = useState(0);

  // 上传表单
  const fileRef = useRef<HTMLInputElement | null>(null);
  const [file, setFile] = useState<File | null>(null);
  const [uploadName, setUploadName] = useState('');
  const [uploadVisibility, setUploadVisibility] = useState<LyricVisibility>('private');
  const [uploadEncoding, setUploadEncoding] = useState('auto');
  const [uploading, setUploading] = useState(false);
  const [uploadPercent, setUploadPercent] = useState<number | null>(null);
  const [uploadNotice, setUploadNotice] = useState<string | null>(null);
  const [uploadError, setUploadError] = useState<string | null>(null);

  // 行内操作
  const [editing, setEditing] = useState<Lyric | null>(null);
  const [deleting, setDeleting] = useState<Lyric | null>(null);
  const [deleteBusy, setDeleteBusy] = useState(false);

  useEffect(() => {
    document.title = '歌词库 · 个人音乐站';
  }, []);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQ(q.trim()), 350);
    return () => window.clearTimeout(timer);
  }, [q]);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    listLyrics({ q: debouncedQ, mine: mineOnly, page, page_size: PAGE_SIZE })
      .then((data) => {
        if (cancelled) return;
        setItems(data.items);
        setTotal(data.total);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setItems([]);
        setTotal(0);
        setError(getErrorMessage(err, '歌词库加载失败'));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [debouncedQ, mineOnly, page, reloadToken]);

  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE));

  async function handleUpload(event: FormEvent) {
    event.preventDefault();
    if (uploading) return;
    const picked = file;
    if (!picked) {
      setUploadError('请先选择 .lrc 或 .txt 歌词文件');
      return;
    }
    const ext = picked.name.split('.').pop()?.toLowerCase() ?? '';
    if (!LYRIC_EXT.includes(ext)) {
      setUploadError('只支持 .lrc / .txt 歌词文件');
      return;
    }
    setUploadError(null);
    setUploadNotice(null);
    setUploading(true);
    setUploadPercent(0);
    try {
      const handle = uploadDirect(picked, (progress) => setUploadPercent(progress.percent));
      const fileInfo = await handle.promise;
      const created = await createLyric({
        file_id: fileInfo.id,
        name: uploadName.trim() || undefined,
        visibility: uploadVisibility,
        encoding: uploadEncoding as LyricEncoding,
      });
      setUploadNotice(`已登记《${created.name}》`);
      setFile(null);
      setUploadName('');
      setUploadPercent(null);
      if (fileRef.current) fileRef.current.value = '';
      setPage(1);
      setReloadToken((token) => token + 1);
    } catch (err) {
      setUploadError(getErrorMessage(err, '歌词上传失败'));
    } finally {
      setUploading(false);
      setUploadPercent(null);
    }
  }

  async function handleDelete() {
    if (!deleting) return;
    setDeleteBusy(true);
    try {
      await deleteLyric(deleting.id);
      setItems((current) => current.filter((item) => item.id !== deleting.id));
      setTotal((value) => Math.max(0, value - 1));
      setDeleting(null);
      // 删掉的是本页最后一条：回退一页，避免停在空页
      if (items.length === 1 && page > 1) setPage((value) => value - 1);
    } catch (err) {
      setError(getErrorMessage(err, '删除失败'));
    } finally {
      setDeleteBusy(false);
    }
  }

  function handleSaved(updated: Lyric) {
    setItems((current) => current.map((item) => (item.id === updated.id ? updated : item)));
  }

  const isEmpty = !loading && !error && items.length === 0;

  return (
    <section className="page">
      <header className="page__head">
        <div>
          <h1 className="page__title">歌词库</h1>
          <p className="page__sub">
            {loading ? '正在加载…' : total > 0 ? `共 ${total} 份歌词` : '还没有登记的歌词'}
          </p>
        </div>
      </header>

      {canUpload && (
        <form className="panel" onSubmit={handleUpload}>
          <h2 className="panel__title">上传歌词</h2>
          <p className="notice">
            支持 .lrc / .txt；文件先上传，再登记到歌词库。登记后可在「我的条目」里给歌曲挂上。
          </p>
          <label className="field">
            <span className="field__label">歌词文件</span>
            <input
              ref={fileRef}
              className="input input--file"
              type="file"
              accept=".lrc,.txt,text/plain"
              disabled={uploading}
              onChange={(event) => {
                setFile(event.target.files?.[0] ?? null);
                setUploadNotice(null);
                setUploadError(null);
              }}
            />
          </label>
          <div className="field__grid">
            <label className="field">
              <span className="field__label">名称（可选）</span>
              <input
                className="input"
                value={uploadName}
                maxLength={200}
                placeholder="默认用文件名"
                onChange={(event) => setUploadName(event.target.value)}
                disabled={uploading}
              />
            </label>
            <label className="field">
              <span className="field__label">可见性</span>
              <select
                className="select select--block"
                value={uploadVisibility}
                onChange={(event) => setUploadVisibility(event.target.value as LyricVisibility)}
                disabled={uploading}
              >
                {VISIBILITY_OPTIONS.map((option) => (
                  <option key={option.value} value={option.value}>
                    {option.label} · {option.hint}
                  </option>
                ))}
              </select>
            </label>
            <label className="field">
              <span className="field__label">编码</span>
              <select
                className="select select--block"
                value={uploadEncoding}
                onChange={(event) => setUploadEncoding(event.target.value)}
                disabled={uploading}
              >
                {ENCODING_OPTIONS.map((option) => (
                  <option key={option.value} value={option.value}>
                    {option.label} · {option.hint}
                  </option>
                ))}
              </select>
              <span className="field__hint">不确定就选「自动判断」，GB2312/GBK 会被识别并转成 UTF-8</span>
            </label>
          </div>
          {uploadPercent != null && <p className="page__sub">上传中 {uploadPercent}%</p>}
          {uploadNotice && <p className="form__notice">{uploadNotice}</p>}
          {uploadError && <p className="form__error">{uploadError}</p>}
          <div className="panel__actions">
            <button type="submit" className="btn btn--primary btn--sm" disabled={uploading}>
              {uploading ? '上传中…' : '上传并登记'}
            </button>
          </div>
        </form>
      )}

      <div className="library-tools">
        <div className="search">
          <Icon name="search" size={18} className="search__icon" />
          <input
            className="search__input"
            type="search"
            inputMode="search"
            placeholder="搜索歌词名称"
            value={q}
            onChange={(event) => {
              setQ(event.target.value);
              setPage(1);
            }}
            aria-label="搜索歌词"
          />
        </div>
        <div className="chips">
          <button
            type="button"
            className={`chip${mineOnly ? ' is-active' : ''}`}
            aria-pressed={mineOnly}
            onClick={() => {
              setMineOnly((value) => !value);
              setPage(1);
            }}
          >
            只看我的
          </button>
        </div>
      </div>

      {error && <ErrorBanner message={error} onRetry={() => setReloadToken((t) => t + 1)} />}

      {loading ? (
        <Loading label="正在加载歌词库…" />
      ) : isEmpty ? (
        debouncedQ || mineOnly ? (
          <EmptyState
            title="没有匹配的歌词"
            description="换个关键词，或关掉「只看我的」再看看。"
            action={
              <button
                type="button"
                className="btn btn--ghost"
                onClick={() => {
                  setQ('');
                  setMineOnly(false);
                  setPage(1);
                }}
              >
                清除筛选
              </button>
            }
          />
        ) : (
          <EmptyState
            title="歌词库还是空的"
            description="上传 .lrc / .txt 歌词后，就能在「我的条目」里把它挂到歌曲上。"
            action={
              canUpload ? (
                <Link to="/mine" className="btn btn--ghost">
                  去我的条目
                </Link>
              ) : undefined
            }
          />
        )
      ) : (
        <>
          <ul className="row-list">
            {items.map((lyric) => {
              const canManage = isAdmin || lyric.owner_id === myId;
              return (
                <li className="lyric-row" key={lyric.id}>
                  <span className="lyric-row__mark" aria-hidden="true">
                    <Icon name="lyrics" size={20} />
                  </span>
                  <div className="lyric-row__body">
                    <p className="lyric-row__title">{lyric.name}</p>
                    <p className="lyric-row__meta">
                      <span
                        className={`tag${lyric.visibility === 'public' ? ' tag--ok' : ''}`}
                      >
                        {visibilityLabel(lyric.visibility)}
                      </span>
                      {lyric.owner_id === myId && <span className="tag tag--accent">我的</span>}
                      <span className="muted">{encodingLabel(lyric.encoding ?? 'auto')}</span>
                      <span className="muted">{formatBytes(lyric.size_bytes)}</span>
                      <span className="muted">被引用 {lyric.used_by} 次</span>
                      <span className="muted">{formatDateTime(lyric.created_at)}</span>
                    </p>
                  </div>
                  {canManage && (
                    <div className="lyric-row__actions">
                      <a
                        className="icon-btn"
                        href={lyricDownloadUrl(lyric.id)}
                        download={lyric.name}
                        aria-label={`下载歌词 ${lyric.name}`}
                        title="下载原始歌词文件"
                      >
                        <Icon name="download" size={16} />
                      </a>
                      <button
                        type="button"
                        className="icon-btn"
                        aria-label={`编辑歌词 ${lyric.name}`}
                        onClick={() => setEditing(lyric)}
                      >
                        <Icon name="edit" size={16} />
                      </button>
                      <button
                        type="button"
                        className="icon-btn icon-btn--danger"
                        aria-label={`删除歌词 ${lyric.name}`}
                        onClick={() => setDeleting(lyric)}
                      >
                        <Icon name="trash" size={16} />
                      </button>
                    </div>
                  )}
                </li>
              );
            })}
          </ul>

          {totalPages > 1 && (
            <div className="pager">
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                disabled={page <= 1 || loading}
                onClick={() => setPage((value) => Math.max(1, value - 1))}
              >
                上一页
              </button>
              <span className="pager__info">
                第 {page} / {totalPages} 页
              </span>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                disabled={page >= totalPages || loading}
                onClick={() => setPage((value) => value + 1)}
              >
                下一页
              </button>
            </div>
          )}
        </>
      )}

      {editing && (
        <LyricEditDialog lyric={editing} onClose={() => setEditing(null)} onSaved={handleSaved} />
      )}

      {deleting && (
        <ConfirmDialog
          title="删除歌词"
          message={`确定删除歌词《${deleting.name}》吗？${
            deleting.used_by > 0
              ? `它正被 ${deleting.used_by} 个条目引用，删除登记后这些条目将不再有歌词。`
              : '删除只移除歌词库里的登记，不会立刻清理文件。'
          }`}
          confirmLabel="删除"
          danger
          busy={deleteBusy}
          onConfirm={() => void handleDelete()}
          onCancel={() => setDeleting(null)}
        />
      )}
    </section>
  );
}
