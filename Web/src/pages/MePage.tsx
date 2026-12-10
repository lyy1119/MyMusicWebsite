import { useEffect, useState, type FormEvent } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../auth/useAuth';
import type { ColorScheme } from '../api/types';
import { ErrorBanner, Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { PasswordDialog } from '../components/PasswordDialog';
import { formatBytes, formatDateTime, formatPercent, roleLabel } from '../utils/format';
import { getErrorMessage } from '../utils/problem';

const THEME_OPTIONS: { value: ColorScheme; label: string }[] = [
  { value: 'light', label: '浅色' },
  { value: 'dark', label: '深色' },
  { value: 'auto', label: '跟随系统' },
];

/** 我的：资料、配额、主题切换、退出登录。 */
export function MePage() {
  const { me, saveMe, reloadMe, signOut, setColorScheme, colorScheme } = useAuth();
  const [displayName, setDisplayName] = useState('');
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [signingOut, setSigningOut] = useState(false);

  useEffect(() => {
    document.title = '我的 · 个人音乐站';
  }, []);

  useEffect(() => {
    setDisplayName(me?.display_name ?? '');
  }, [me?.display_name]);

  if (!me) return <Loading label="正在加载账号信息…" />;

  const quota = me.quota ?? { limit_bytes: me.upload_limit_bytes, used_bytes: me.upload_used_bytes };
  const unlimited = quota.limit_bytes < 0;
  const ratio = unlimited || quota.limit_bytes === 0 ? 0 : Math.min(1, quota.used_bytes / quota.limit_bytes);

  async function handleSaveName(event: FormEvent) {
    event.preventDefault();
    setError(null);
    setSaved(false);
    const next = displayName.trim();
    if (!next) {
      setError('显示名称不能为空');
      return;
    }
    if (next === me?.display_name) {
      setSaved(true);
      return;
    }
    setSaving(true);
    try {
      await saveMe({ display_name: next });
      setSaved(true);
      window.setTimeout(() => setSaved(false), 2000);
    } catch (err) {
      setError(getErrorMessage(err, '保存失败'));
    } finally {
      setSaving(false);
    }
  }

  async function handleTheme(mode: ColorScheme) {
    setError(null);
    try {
      await setColorScheme(mode);
    } catch (err) {
      setError(getErrorMessage(err, '主题设置未能同步到服务器，已回退'));
    }
  }

  async function handleSignOut() {
    setSigningOut(true);
    try {
      await signOut();
    } finally {
      setSigningOut(false);
    }
  }

  return (
    <section className="page">
      <header className="page__head">
        <div>
          <h1 className="page__title">我的</h1>
          <p className="page__sub">账号资料与偏好设置</p>
        </div>
      </header>

      {error && <ErrorBanner message={error} />}

      <article className="panel profile">
        <div className="profile__head">
          <span className="avatar" aria-hidden="true">
            {(me.display_name || me.handle || '?').slice(0, 1).toUpperCase()}
          </span>
          <div>
            <p className="profile__name">{me.display_name || me.handle}</p>
            <p className="page__sub">
              @{me.handle}
              <span className="tag tag--accent">{roleLabel(me.role)}</span>
            </p>
          </div>
        </div>

        <dl className="kv">
          <div className="kv__row">
            <dt>邮箱</dt>
            <dd>{me.email}</dd>
          </div>
          <div className="kv__row">
            <dt>登录密码</dt>
            <dd className="kv__row-action">
              <span>{me.has_password ? '已设置' : '未设置'}</span>
              <button
                type="button"
                className="link-btn"
                onClick={() => setPasswordOpen(true)}
              >
                {me.has_password ? '修改密码' : '设置密码'}
              </button>
            </dd>
          </div>
          <div className="kv__row">
            <dt>账号状态</dt>
            <dd>{me.status}</dd>
          </div>
          <div className="kv__row">
            <dt>上次登录</dt>
            <dd>{formatDateTime(me.last_login_at)}</dd>
          </div>
          <div className="kv__row">
            <dt>创建时间</dt>
            <dd>{formatDateTime(me.created_at)}</dd>
          </div>
        </dl>
      </article>

      <article className="panel">
        <h2 className="panel__title">内容管理</h2>
        <div className="link-list">
          <Link to="/mine" className="link-row">
            <Icon name="library" size={19} />
            <span className="link-row__text">
              <span className="link-row__title">我的条目</span>
              <span className="link-row__sub">编辑或删除自己上传的歌曲与 MV</span>
            </span>
            <Icon name="chevron-left" size={16} className="link-row__arrow" />
          </Link>
          <Link to="/lyrics" className="link-row">
            <Icon name="lyrics" size={19} />
            <span className="link-row__text">
              <span className="link-row__title">歌词库</span>
              <span className="link-row__sub">上传 .lrc / .txt，给歌曲挂歌词</span>
            </span>
            <Icon name="chevron-left" size={16} className="link-row__arrow" />
          </Link>
          <Link to="/playlists" className="link-row">
            <Icon name="playlist" size={19} />
            <span className="link-row__text">
              <span className="link-row__title">我的歌单</span>
              <span className="link-row__sub">新建歌单、调整顺序、播放全部</span>
            </span>
            <Icon name="chevron-left" size={16} className="link-row__arrow" />
          </Link>
          <Link to="/history" className="link-row">
            <Icon name="history" size={19} />
            <span className="link-row__text">
              <span className="link-row__title">收听历史</span>
              <span className="link-row__sub">最近播放记录与续播进度</span>
            </span>
            <Icon name="chevron-left" size={16} className="link-row__arrow" />
          </Link>
        </div>
      </article>

      <article className="panel">
        <h2 className="panel__title">上传配额</h2>
        <div className="progress progress--thick" role="progressbar" aria-valuenow={Math.round(ratio * 100)} aria-valuemin={0} aria-valuemax={100}>
          <span className="progress__bar" style={{ width: `${ratio * 100}%` }} />
        </div>
        <p className="page__sub">
          {unlimited
            ? `已用 ${formatBytes(quota.used_bytes)} · 无限制`
            : `已用 ${formatBytes(quota.used_bytes)} / ${formatBytes(quota.limit_bytes)}（${formatPercent(ratio)}）`}
        </p>
      </article>

      <article className="panel">
        <h2 className="panel__title">显示名称</h2>
        <form className="form" onSubmit={handleSaveName}>
          <label className="field">
            <span className="sr-only">显示名称</span>
            <input
              className="input"
              value={displayName}
              maxLength={64}
              onChange={(event) => {
                setDisplayName(event.target.value);
                setSaved(false);
              }}
              placeholder="显示名称"
              disabled={saving}
            />
          </label>
          <div className="panel__actions">
            <button type="submit" className="btn btn--primary btn--sm" disabled={saving}>
              {saving ? '保存中…' : '保存'}
            </button>
            {saved && <span className="form__notice">已保存</span>}
          </div>
        </form>
      </article>

      <article className="panel">
        <h2 className="panel__title">主题</h2>
        <div className="segmented" role="group" aria-label="主题模式">
          {THEME_OPTIONS.map((option) => (
            <button
              key={option.value}
              type="button"
              className={`segmented__item${colorScheme === option.value ? ' is-active' : ''}`}
              aria-pressed={colorScheme === option.value}
              onClick={() => void handleTheme(option.value)}
            >
              {option.label}
            </button>
          ))}
        </div>
        <p className="page__sub">主题会同时保存在账号偏好与本地，换设备登录后保持一致。</p>
      </article>

      <article className="panel">
        <button type="button" className="btn btn--ghost btn--block" onClick={() => void handleSignOut()} disabled={signingOut}>
          <Icon name="logout" size={18} /> {signingOut ? '退出中…' : '退出登录'}
        </button>
      </article>

      {passwordOpen && (
        <PasswordDialog
          email={me.email}
          hasPassword={me.has_password}
          onClose={() => setPasswordOpen(false)}
          onSaved={() => {
            setPasswordOpen(false);
            void reloadMe();
          }}
        />
      )}
    </section>
  );
}
