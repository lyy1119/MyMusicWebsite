import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../auth/useAuth';
import { VersionFooter } from '../components/VersionFooter';
import { ErrorBanner, Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { formatBytes, formatDateTime, formatPercent, roleLabel } from '../utils/format';

/** 我的：账号资料、内容管理入口、上传配额、设置与退出登录。 */
export function MePage() {
  const { me, signOut } = useAuth();
  const [error, setError] = useState<string | null>(null);
  const [signingOut, setSigningOut] = useState(false);

  useEffect(() => {
    document.title = '我的 · 个人音乐站';
  }, []);

  if (!me) return <Loading label="正在加载账号信息…" />;

  const quota = me.quota ?? { limit_bytes: me.upload_limit_bytes, used_bytes: me.upload_used_bytes };
  const unlimited = quota.limit_bytes < 0;
  const ratio = unlimited || quota.limit_bytes === 0 ? 0 : Math.min(1, quota.used_bytes / quota.limit_bytes);

  async function handleSignOut() {
    setSigningOut(true);
    setError(null);
    try {
      await signOut();
    } catch {
      setError('退出登录失败，请稍后重试');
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
              <Link to="/settings" className="link-btn">
                前往设置
              </Link>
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

      <Link to="/settings" className="panel link-row link-row--solo">
        <Icon name="settings" size={19} />
        <span className="link-row__text">
          <span className="link-row__title">设置</span>
          <span className="link-row__sub">显示名称、登录密码、主题、界面布局</span>
        </span>
        <Icon name="chevron-left" size={16} className="link-row__arrow" />
      </Link>

      <article className="panel">
        <button type="button" className="btn btn--ghost btn--block" onClick={() => void handleSignOut()} disabled={signingOut}>
          <Icon name="logout" size={18} /> {signingOut ? '退出中…' : '退出登录'}
        </button>
      </article>

      <VersionFooter />
    </section>
  );
}
