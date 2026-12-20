import { useEffect, useState, useSyncExternalStore } from 'react';
import {
  getDesktopBridgeStatus,
  loadDesktopLyricsSettings,
  saveDesktopLyricsSettings,
  subscribeDesktopBridgeStatus,
} from './store';
import type { DesktopLyricsSettings as Settings } from './types';

const STATE_LABELS: Record<string, string> = {
  disabled: '未启用',
  connecting: '连接中…',
  connected: '已连接',
  disconnected: '未连接（等待重连）',
  error: '连接失败',
};

/**
 * 设置页「桌面歌词」标签页：本地设置（localStorage），不写入服务器偏好。
 * 连接密钥（配对令牌）以 Rainmeter 皮肤文件里的 Token 为准，这里只是本地填入。
 */
export function DesktopLyricsSettingsPanel() {
  const [settings, setSettings] = useState<Settings>(() => loadDesktopLyricsSettings());
  const status = useSyncExternalStore(subscribeDesktopBridgeStatus, getDesktopBridgeStatus);

  useEffect(() => {
    // 其他标签页改了本地设置时同步过来
    setSettings(loadDesktopLyricsSettings());
  }, []);

  function update(patch: Partial<Settings>) {
    saveDesktopLyricsSettings(patch);
    setSettings(loadDesktopLyricsSettings());
  }

  return (
    <>
      <article className="panel">
        <h2 className="panel__title">桌面歌词（Rainmeter）</h2>
        <p className="page__sub">
          设置仅保存在本地。启用后，网页会把当前播放的歌词与进度发送给本机的 Rainmeter 插件，
          由皮肤在桌面上显示（不需要停留在播放详情页）。
        </p>

        <label className="check-row">
          <input
            type="checkbox"
            checked={settings.enabled}
            onChange={(event) => update({ enabled: event.target.checked })}
          />
          <span>启用桌面歌词</span>
        </label>

        <label className="field">
          <span className="field__label">连接地址</span>
          <input
            className="input"
            value={settings.url}
            placeholder="wss://127.0.0.1:18766/ws"
            onChange={(event) => update({ url: event.target.value })}
            spellCheck={false}
          />
          <span className="field__hint">
            本机地址：HTTPS 站点用 <code>wss://127.0.0.1:18766/ws</code>（皮肤会自动启动本机 TLS 代理并信任它生成的证书）；
            http 站点可直接用 <code>ws://127.0.0.1:18765/ws</code>。
          </span>
        </label>

        <label className="field">
          <span className="field__label">连接密钥</span>
          <input
            className="input"
            value={settings.token}
            placeholder="与皮肤文件里的 Token 一致"
            onChange={(event) => update({ token: event.target.value })}
            spellCheck={false}
          />
          <span className="field__hint">
            密钥保存在 Rainmeter 皮肤文件中（Lyrics.ini 的 Token 选项），这里填入同一串。
          </span>
        </label>

        <p className="field__hint">
          连接状态：<strong>{STATE_LABELS[status.state] ?? status.state}</strong>
          {status.trackTitle ? ` · 正在同步《${status.trackTitle}》` : ''}
          {status.lyricsStatus === 'ready'
            ? ' · 歌词已就绪'
            : status.lyricsStatus === 'loading'
              ? ' · 歌词加载中'
              : status.lyricsStatus === 'unavailable'
                ? ' · 当前无歌词'
                : ''}
        </p>
        {status.detail && <p className="form__error">{status.detail}</p>}
      </article>
    </>
  );
}
