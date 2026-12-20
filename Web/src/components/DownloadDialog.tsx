import { useState } from 'react';
import { refreshSession } from '../api/client';
import type { DownloadOption } from '../api/types';
import { tokenExpiresAt, tokenStore } from '../auth/token';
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
  // 附加内容：下载音频时可一并带走歌词与封面（可选）
  const [withLyrics, setWithLyrics] = useState(true);
  const [withCover, setWithCover] = useState(true);

  /**
   * 下载是浏览器直接导航到 /download?access_token=...，无法带 Authorization 头，
   * 所以令牌必须仍在有效期内；这里先做一次「快过期就刷新」，避免下载变成 401 错误页。
   */
  async function startDownload(option: DownloadOption) {
    if (busy) return;
    setBusy(option.quality);
    try {
      const token = tokenStore.getAccessToken();
      const exp = tokenExpiresAt(token);
      if (exp > 0 && exp * 1000 - Date.now() < 60_000) {
        try {
          await refreshSession();
        } catch {
          // 刷新失败就用旧令牌，服务端会给 401，用户可重新登录
        }
      }
      const trigger = (href: string) => {
        const link = document.createElement('a');
        link.href = href;
        link.rel = 'noopener';
        link.download = '';
        document.body.appendChild(link);
        link.click();
        link.remove();
      };
      trigger(downloadUrl(entryId, option.quality));
      // 附加的歌词 / 封面：稍等一下再触发，避免浏览器把多个下载合并/忽略
      if (withLyrics && lyricsId) {
        window.setTimeout(() => trigger(lyricDownloadUrl(lyricsId)), 300);
      }
      if (withCover && hasCover) {
        window.setTimeout(() => trigger(coverDownloadUrl(entryId)), 600);
      }
    } finally {
      setBusy(null);
    }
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
                  disabled={busy === option.quality}
                  onClick={() => void startDownload(option)}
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
                  disabled={busy === option.quality}
                  onClick={() => void startDownload(option)}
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

      {(hasCover || lyricsId) && options.length > 0 && (
        <>
          <h3 className="panel__title">附加内容</h3>
          <ul className="download-list">
            {lyricsId && (
              <li>
                <label className="download-list__item download-list__item--check">
                  <input
                    type="checkbox"
                    checked={withLyrics}
                    onChange={(event) => setWithLyrics(event.target.checked)}
                  />
                  <span className="download-list__label">同时下载歌词</span>
                  <span className="download-list__meta">.lrc</span>
                </label>
              </li>
            )}
            {hasCover && (
              <li>
                <label className="download-list__item download-list__item--check">
                  <input
                    type="checkbox"
                    checked={withCover}
                    onChange={(event) => setWithCover(event.target.checked)}
                  />
                  <span className="download-list__label">同时下载封面</span>
                  <span className="download-list__meta">512×512</span>
                </label>
              </li>
            )}
          </ul>
        </>
      )}

      {options.length === 0 && <p className="modal__text">暂无可下载的文件。</p>}
    </Modal>
  );
}
