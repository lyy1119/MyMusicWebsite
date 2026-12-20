import { useEffect, useState, type FormEvent } from 'react';
import type { ColorScheme, UIStyle } from '../api/types';
import { COVER_BLUR_MAX, COVER_BLUR_MIN, type UIPrefs } from '../auth/context';
import { useAuth } from '../auth/useAuth';
import { Icon, type IconName } from '../components/Icon';
import { PasswordDialog } from '../components/PasswordDialog';
import { ACCENT_PRESETS } from '../theme/theme';
import { DesktopLyricsSettingsPanel } from '../desktop/DesktopLyricsSettings';
import { getErrorMessage } from '../utils/problem';

type TabID = 'account' | 'appearance' | 'play' | 'layout' | 'desktop';

const TABS: { id: TabID; label: string; icon: IconName }[] = [
  { id: 'account', label: '账号', icon: 'user' },
  { id: 'appearance', label: '外观', icon: 'image' },
  { id: 'play', label: '播放', icon: 'play' },
  { id: 'layout', label: '个性化', icon: 'grid' },
  { id: 'desktop', label: '桌面歌词', icon: 'lyrics' },
];

const THEME_OPTIONS: { value: ColorScheme; label: string }[] = [
  { value: 'light', label: '浅色' },
  { value: 'dark', label: '深色' },
  { value: 'auto', label: '跟随系统' },
];

const DEFAULT_AUDIO_QUALITY_OPTIONS: { value: string; label: string }[] = [
  { value: 'hires', label: 'Hi-Res' },
  { value: 'lossless', label: '无损' },
  { value: 'lossless_ogg', label: '无损 Ogg' },
  { value: 'hq', label: '高品质' },
  { value: 'standard', label: '标准' },
  { value: 'fluent', label: '流畅' },
];

const DEFAULT_VIDEO_QUALITY_OPTIONS: { value: string; label: string }[] = [
  { value: 'high', label: '1080p' },
  { value: 'medium', label: '720p' },
  { value: 'fluent', label: '480p' },
  { value: 'original', label: '原画' },
];

const NAV_STYLES: { value: UIStyle; label: string; hint: string }[] = [
  { value: 'classic', label: '经典', hint: '导航在顶栏右侧' },
  { value: 'dock', label: 'dock', hint: '导航泊靠在页面底部' },
];

const PLAYER_STYLES: { value: UIStyle; label: string; hint: string }[] = [
  { value: 'classic', label: '经典', hint: '播放条贴底整条' },
  { value: 'dock', label: 'dock', hint: '悬浮胶囊，浮在底部之上' },
];

/** 设置：账号 / 外观 / 个性化（导航与播放组件样式）。 */
export function SettingsPage() {
  const { me, saveMe, colorScheme, setColorScheme, uiPrefs, setUIPrefs, accent, setAccent } = useAuth();
  const [tab, setTab] = useState<TabID>('layout');

  const [displayName, setDisplayName] = useState(me?.display_name ?? '');
  const [savingName, setSavingName] = useState(false);
  const [nameSaved, setNameSaved] = useState(false);
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [emailOpen, setEmailOpen] = useState(false);
  const [emailDraft, setEmailDraft] = useState('');
  const [emailBusy, setEmailBusy] = useState(false);
  const [emailError, setEmailError] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [styleBusy, setStyleBusy] = useState(false);
  const [accentBusy, setAccentBusy] = useState(false);

  useEffect(() => {
    document.title = '设置 · 个人音乐站';
  }, []);

  useEffect(() => {
    setDisplayName(me?.display_name ?? '');
  }, [me?.display_name]);

  async function handleSaveEmail(event: FormEvent) {
    event.preventDefault();
    const next = emailDraft.trim();
    if (!next) {
      setEmailError('邮箱不能为空');
      return;
    }
    if (next.toLowerCase() === (me?.email ?? '').toLowerCase()) {
      setEmailOpen(false);
      return;
    }
    setEmailBusy(true);
    setEmailError(null);
    try {
      await saveMe({ email: next });
      setEmailOpen(false);
    } catch (err: unknown) {
      setEmailError(getErrorMessage(err, '修改邮箱失败'));
    } finally {
      setEmailBusy(false);
    }
  }

  async function handleSaveName(event: FormEvent) {
    event.preventDefault();
    if (savingName) return;
    setSavingName(true);
    setError(null);
    try {
      await saveMe({ display_name: displayName.trim() });
      setNameSaved(true);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '保存失败'));
    } finally {
      setSavingName(false);
    }
  }

  async function handleAccent(color: string) {
    setAccentBusy(true);
    setError(null);
    try {
      await setAccent(color);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '主题色保存失败'));
    } finally {
      setAccentBusy(false);
    }
  }

  async function handleStyle(patch: Partial<UIPrefs>) {
    setStyleBusy(true);
    setError(null);
    try {
      await setUIPrefs(patch);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '样式保存失败'));
    } finally {
      setStyleBusy(false);
    }
  }

  if (!me) return null;

  return (
    <section className="page">
      <header className="page__head">
        <div>
          <h1 className="page__title">设置</h1>
          <p className="page__sub">账号资料、外观与个性化布局</p>
        </div>
      </header>

      {error && <p className="form__error">{error}</p>}

      <div className="settings">
        <nav className="settings__side" aria-label="设置分类">
          {TABS.map((item) => (
            <button
              key={item.id}
              type="button"
              className={`settings__tab${tab === item.id ? ' is-active' : ''}`}
              aria-pressed={tab === item.id}
              onClick={() => setTab(item.id)}
            >
              <Icon name={item.icon} size={16} />
              {item.label}
            </button>
          ))}
        </nav>

        <div className="settings__body">
          {tab === 'account' && (
            <>
              <article className="panel">
                <h2 className="panel__title">账号</h2>
                <dl className="kv">
                  <div className="kv__row">
                    <dt>用户 ID</dt>
                    <dd>@{me.handle}</dd>
                  </div>
                  <div className="kv__row">
                    <dt>邮箱</dt>
                    <dd className="kv__row-action">
                      <span>{me.email}</span>
                      <button type="button" className="link-btn" onClick={() => setEmailOpen(true)}>
                        修改邮箱
                      </button>
                    </dd>
                  </div>
                  <div className="kv__row">
                    <dt>登录密码</dt>
                    <dd className="kv__row-action">
                      <span>{me.has_password ? '已设置' : '未设置'}</span>
                      {me.password_change_locked ? (
                        <span className="muted">该用户被禁止修改密码</span>
                      ) : (
                        <button
                          type="button"
                          className="link-btn"
                          onClick={() => setPasswordOpen(true)}
                        >
                          {me.has_password ? '修改密码' : '设置密码'}
                        </button>
                      )}
                    </dd>
                  </div>
                </dl>
              </article>

              <article className="panel">
                <h2 className="panel__title">显示名称</h2>
                <form className="form" onSubmit={handleSaveName}>
                  <label className="field">
                    <span className="field__label">显示名称</span>
                    <input
                      className="input"
                      value={displayName}
                      maxLength={64}
                      placeholder="显示名称"
                      onChange={(event) => {
                        setDisplayName(event.target.value);
                        setNameSaved(false);
                      }}
                      disabled={savingName}
                    />
                  </label>
                  <div className="panel__actions">
                    <button type="submit" className="btn btn--primary btn--sm" disabled={savingName}>
                      {savingName ? '保存中…' : '保存'}
                    </button>
                    {nameSaved && <span className="form__notice">已保存</span>}
                  </div>
                </form>
              </article>
            </>
          )}

          {tab === 'appearance' && (
            <>
            <article className="panel">
              <h2 className="panel__title">主题</h2>
              <div className="segmented" role="group" aria-label="主题模式">
                {THEME_OPTIONS.map((option) => (
                  <button
                    key={option.value}
                    type="button"
                    className={`segmented__item${colorScheme === option.value ? ' is-active' : ''}`}
                    aria-pressed={colorScheme === option.value}
                    onClick={() => void setColorScheme(option.value)}
                  >
                    {option.label}
                  </button>
                ))}
              </div>
              <p className="page__sub">主题会同时保存在账号偏好与本地，换设备登录后保持一致。</p>
            </article>

            <article className="panel">
              <h2 className="panel__title">主题色</h2>
              <p className="page__sub">改变按钮、高亮、进度条等控件的强调色。</p>

              <div className="accent-row" role="group" aria-label="预设主题色">
                {ACCENT_PRESETS.map((preset) => (
                  <button
                    key={preset.value}
                    type="button"
                    className={`accent-dot${accent.toLowerCase() === preset.value ? ' is-active' : ''}`}
                    style={{ background: preset.value }}
                    aria-label={preset.label}
                    aria-pressed={accent.toLowerCase() === preset.value}
                    title={preset.label}
                    disabled={accentBusy}
                    onClick={() => void handleAccent(preset.value)}
                  />
                ))}
              </div>

              <div className="accent-custom">
                <label className="accent-custom__field">
                  <span className="field__label">自定义颜色</span>
                  <input
                    type="color"
                    className="accent-custom__picker"
                    value={accent || '#9b85ff'}
                    disabled={accentBusy}
                    onChange={(event) => void handleAccent(event.target.value)}
                  />
                </label>
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  disabled={accentBusy || !accent}
                  onClick={() => void handleAccent('')}
                >
                  恢复默认
                </button>
                <span className="accent-custom__value">{accent || '内置默认'}</span>
              </div>

              <p className="page__sub">
                预览：
                <span className="accent-preview">
                  <span className="accent-preview__dot" aria-hidden="true" />
                  按钮 / 高亮 / 进度条都会跟随这个颜色
                </span>
              </p>
            </article>
            </>
          )}

          {tab === 'play' && (
            <>
              <article className="panel">
                <h2 className="panel__title">默认码率</h2>
                <label className="field">
                  <span className="field__label">默认音质</span>
                  <select
                    className="input"
                    value={uiPrefs.defaultAudioQuality}
                    disabled={styleBusy}
                    onChange={(event) =>
                      void handleStyle({ defaultAudioQuality: event.target.value })
                    }
                  >
                    {DEFAULT_AUDIO_QUALITY_OPTIONS.map((option) => (
                      <option key={option.value} value={option.value}>
                        {option.label}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="field">
                  <span className="field__label">默认画质（MV）</span>
                  <select
                    className="input"
                    value={uiPrefs.defaultVideoQuality}
                    disabled={styleBusy}
                    onChange={(event) =>
                      void handleStyle({ defaultVideoQuality: event.target.value })
                    }
                  >
                    {DEFAULT_VIDEO_QUALITY_OPTIONS.map((option) => (
                      <option key={option.value} value={option.value}>
                        {option.label}
                      </option>
                    ))}
                  </select>
                </label>
              </article>

            </>
          )}

          {tab === 'desktop' && <DesktopLyricsSettingsPanel />}

          {tab === 'layout' && (
            <>
              <article className="panel">
                <h2 className="panel__title">页面导航</h2>
                <div className="segmented" role="group" aria-label="页面导航样式">
                  {NAV_STYLES.map((option) => (
                    <button
                      key={option.value}
                      type="button"
                      className={`segmented__item${uiPrefs.navStyle === option.value ? ' is-active' : ''}`}
                      aria-pressed={uiPrefs.navStyle === option.value}
                      disabled={styleBusy}
                      onClick={() => void handleStyle({ navStyle: option.value })}
                    >
                      {option.label}
                    </button>
                  ))}
                </div>
                <p className="page__sub">{NAV_STYLES.find((o) => o.value === uiPrefs.navStyle)?.hint}</p>
              </article>

              <article className="panel">
                <h2 className="panel__title">播放小组件</h2>
                <div className="segmented" role="group" aria-label="播放小组件样式">
                  {PLAYER_STYLES.map((option) => (
                    <button
                      key={option.value}
                      type="button"
                      className={`segmented__item${uiPrefs.playerStyle === option.value ? ' is-active' : ''}`}
                      aria-pressed={uiPrefs.playerStyle === option.value}
                      disabled={styleBusy}
                      onClick={() => void handleStyle({ playerStyle: option.value })}
                    >
                      {option.label}
                    </button>
                  ))}
                </div>
                <p className="page__sub">
                  {PLAYER_STYLES.find((o) => o.value === uiPrefs.playerStyle)?.hint}
                </p>
              </article>

              <article className="panel">
                <h2 className="panel__title">封面背景</h2>
                <p className="page__sub">
                  用当前作品的封面填充播放页背景，并做毛玻璃模糊；没有封面的作品自动回退到普通主题背景。
                </p>

                <label className="switch-row">
                  <span className="switch-row__label">启用封面背景</span>
                  <input
                    type="checkbox"
                    className="switch"
                    checked={uiPrefs.coverBackground}
                    disabled={styleBusy}
                    onChange={(event) => void handleStyle({ coverBackground: event.target.checked })}
                  />
                </label>

                <div className={`cover-bg-options${uiPrefs.coverBackground ? '' : ' is-disabled'}`}>
                  <p className="field__label">生效范围</p>
                  <label className="check-row">
                    <input
                      type="checkbox"
                      checked={uiPrefs.coverBackgroundSongs}
                      disabled={styleBusy || !uiPrefs.coverBackground}
                      onChange={(event) =>
                        void handleStyle({ coverBackgroundSongs: event.target.checked })
                      }
                    />
                    歌曲页面
                  </label>
                  <label className="check-row">
                    <input
                      type="checkbox"
                      checked={uiPrefs.coverBackgroundMV}
                      disabled={styleBusy || !uiPrefs.coverBackground}
                      onChange={(event) => void handleStyle({ coverBackgroundMV: event.target.checked })}
                    />
                    MV 页面
                  </label>

                  <label className="field cover-blur">
                    <span className="field__label">
                      模糊强度 <span className="muted">{uiPrefs.coverBackgroundBlur}px</span>
                    </span>
                    <input
                      type="range"
                      className="player__range"
                      min={COVER_BLUR_MIN}
                      max={COVER_BLUR_MAX}
                      step={1}
                      value={uiPrefs.coverBackgroundBlur}
                      disabled={styleBusy || !uiPrefs.coverBackground}
                      style={{
                        ['--progress' as string]: `${
                          ((uiPrefs.coverBackgroundBlur - COVER_BLUR_MIN) /
                            (COVER_BLUR_MAX - COVER_BLUR_MIN)) *
                          100
                        }%`,
                      }}
                      onChange={(event) =>
                        void handleStyle({ coverBackgroundBlur: Number(event.target.value) })
                      }
                    />
                  </label>
                </div>
              </article>

              <article className="panel">
                <h2 className="panel__title">组合效果</h2>
                <ul className="settings__combo">
                  <li>
                    <strong>都选 dock</strong>：导航在页面最底部，播放胶囊浮在它上方（旧版样式）
                  </li>
                  <li>
                    <strong>都选经典</strong>：导航在顶栏右侧，播放条贴在页面最底部（当前默认）
                  </li>
                  <li>
                    <strong>导航 dock + 播放经典</strong>：导航在上、播放条贴最底
                  </li>
                  <li>
                    <strong>导航经典 + 播放 dock</strong>：导航在顶栏，播放胶囊浮在底部
                  </li>
                </ul>
              </article>
            </>
          )}
        </div>
      </div>

      {emailOpen && (
        <div className="modal" role="dialog" aria-modal="true" aria-label="修改邮箱">
          <div className="modal__panel">
            <h2 className="modal__title">修改邮箱</h2>
            <p className="field__hint">
              邮箱用于接收登录验证码与审核通知，改完立即生效；登录时用新邮箱获取验证码。
            </p>
            <form className="form" onSubmit={handleSaveEmail}>
              <label className="field">
                <span className="field__label">新邮箱</span>
                <input
                  className="input"
                  type="email"
                  inputMode="email"
                  autoComplete="email"
                  value={emailDraft}
                  onChange={(event) => setEmailDraft(event.target.value)}
                  disabled={emailBusy}
                  required
                />
              </label>
              {emailError && (
                <p className="form__error" role="alert">
                  {emailError}
                </p>
              )}
              <div className="panel__actions">
                <button
                  type="button"
                  className="btn btn--ghost"
                  onClick={() => setEmailOpen(false)}
                  disabled={emailBusy}
                >
                  取消
                </button>
                <button className="btn btn--primary" type="submit" disabled={emailBusy}>
                  {emailBusy ? '保存中…' : '保存'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {passwordOpen && (
        <PasswordDialog
          email={me.email}
          hasPassword={me.has_password}
          onClose={() => setPasswordOpen(false)}
          onSaved={() => setPasswordOpen(false)}
        />
      )}
    </section>
  );
}
