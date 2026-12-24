import { useState } from 'react';
import { refreshSession } from '../api/client';
import type { DownloadOption } from '../api/types';
import { tokenExpiresAt } from '../../../Shared/auth';
import { tokenStore } from '../auth/token';
import { formatBytes, qualityLabel } from '../utils/format';
import { coverDownloadUrl, downloadUrl, lyricDownloadUrl } from '../utils/media';
import { Icon } from './Icon';
import { Modal } from './Modal';

interface DownloadDialogProps {
  entryId: string;
  title: string;
  artist?: string | null;
  options: DownloadOption[];
  /** 是否可下载封面（512×512） */
  hasCover?: boolean;
  /** 挂载的歌词 id；没有歌词就不显示「下载歌词」选项 */
  lyricsId?: string | null;
  onClose: () => void;
}

/**
 * 下载弹层：列出可下载的码率档位，点击即按该码率下载。
 * 具体能否下载由后端按「上传者是否开放下载 + 可见性」判定。
 */
export function DownloadDialog({
  entryId,
  title,
  artist,
  options,
  hasCover = false,
  lyricsId = null,
  onClose,
}: DownloadDialogProps) {
  const audio = options.filter((option) => option.kind === 'audio');
  const video = options.filter((option) => option.kind === 'video');

  const [busy, setBusy] = useState<string | null>(null);

  /** 下载是浏览器直接导航到 /download?access_token=...，无法带 Authorization 头， */
  /** 所以令牌必须仍在有效期内；这里先做一次「快过期就刷新」，避免下载变成 401 错误页。 */
  async function ensureFreshToken() {
    const token = tokenStore.getAccessToken();
    const exp = tokenExpiresAt(token);
    if (exp > 0 && exp * 1000 - Date.now() < 60_000) {
      try {
        await refreshSession();
      } catch {
        // 刷新失败就用旧令牌，服务端会给 401，用户可重新登录
      }
    }
  }

  function triggerDownload(href: string) {
    const link = document.createElement('a');
    link.href = href;
    link.rel = 'noopener';
    link.download = '';
    document.body.appendChild(link);
    link.click();
    link.remove();
  }

  async function runDownload(key: string, href: () => string) {
    if (busy) return;
    const session = tokenStore.generation();
    setBusy(key);
    try {
      await ensureFreshToken();
      if (session !== tokenStore.generation()) return;
      triggerDownload(href());
    } finally {
      setBusy(null);
    }
  }

  function startDownload(option: DownloadOption) {
    void runDownload(`${option.kind}:${option.quality}`, () => downloadUrl(entryId, option.quality, option.kind));
  }

  return (
    <Modal
      title="下载"
      onClose={onClose}
      footer={
        <button type="button" className="btn btn--ghost" onClick={onClose}>
          关闭
        </button>
      }
    >
      <p className="modal__text">
        {title}
        {artist ? ` · ${artist}` : ''}
      </p>

      {audio.length > 0 && (
        <>
          <h3 className="panel__title">音频</h3>
          <ul className="download-list">
            {audio.map((option) => (
              <li key={option.quality}>
                <button
                  type="button"
                  className="download-list__item"
                  disabled={busy === `${option.kind}:${option.quality}`}
                  onClick={() => startDownload(option)}
                >
                  <Icon name="download" size={16} />
                  <span className="download-list__label">{option.label || qualityLabel(option.quality)}</span>
                  <span className="download-list__meta">
                    {option.ext ? `.${option.ext}` : ''} · {formatBytes(option.size_bytes)}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </>
      )}

      {video.length > 0 && (
        <>
          <h3 className="panel__title">视频</h3>
          <ul className="download-list">
            {video.map((option) => (
              <li key={option.quality}>
                <button
                  type="button"
                  className="download-list__item"
                  disabled={busy === `${option.kind}:${option.quality}`}
                  onClick={() => startDownload(option)}
                >
                  <Icon name="download" size={16} />
                  <span className="download-list__label">{option.label}</span>
                  <span className="download-list__meta">
                    {option.ext ? `.${option.ext}` : ''} · {formatBytes(option.size_bytes)}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </>
      )}

      {(hasCover || lyricsId) && (
        <>
          <h3 className="panel__title">附加内容</h3>
          <ul className="download-list">
            {lyricsId && (
              <li>
                <button
                  type="button"
                  className="download-list__item"
                  disabled={busy === 'lyrics'}
                  onClick={() => void runDownload('lyrics', () => lyricDownloadUrl(lyricsId))}
                >
                  <Icon name="download" size={16} />
                  <span className="download-list__label">下载歌词</span>
                  <span className="download-list__meta">.lrc</span>
                </button>
              </li>
            )}
            {hasCover && (
              <li>
                <button
                  type="button"
                  className="download-list__item"
                  disabled={busy === 'cover'}
                  onClick={() => void runDownload('cover', () => coverDownloadUrl(entryId))}
                >
                  <Icon name="download" size={16} />
                  <span className="download-list__label">下载封面</span>
                  <span className="download-list__meta">512×512</span>
                </button>
              </li>
            )}
          </ul>
        </>
      )}

      {options.length === 0 && <p className="modal__text">暂无可下载的文件。</p>}
    </Modal>
  );
}
