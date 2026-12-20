import { useEffect, useState, type FormEvent } from 'react';
import { Link } from 'react-router-dom';
import { submitRegistration } from '../api/auth';
import { getPublicConfig } from '../api/site';
import { usePageMeta } from '../utils/meta';
import { getErrorMessage } from '../utils/problem';

const HANDLE_HINT = '2-32 位字母、数字、下划线或短横线，注册后作为登录 ID';

/**
 * 自助注册：只填邮箱 + 想要的用户 ID（可留言），提交后进入管理员审核队列。
 * 审核通过后即可用「邮箱验证码」登录，再在设置里设置密码。
 */
export function RegisterPage() {
  usePageMeta({
    title: '申请注册 - 个人音乐站',
    description: '填写邮箱与想要的用户 ID 提交注册申请，管理员审核通过后即可登录。',
  });

  const [handle, setHandle] = useState('');
  const [email, setEmail] = useState('');
  const [note, setNote] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [done, setDone] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // 后台关掉「开放注册」时，这里直接说明，而不是让用户填完才被拒
  const [closed, setClosed] = useState(false);

  useEffect(() => {
    let cancelled = false;
    getPublicConfig()
      .then((config) => {
        if (!cancelled) setClosed(config.registration_open === false);
      })
      .catch(() => {
        // 拿不到配置就不拦着，后端仍会按开关校验
      });
    return () => {
      cancelled = true;
    };
  }, []);

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (submitting) return;
    const h = handle.trim();
    const e = email.trim();
    if (!h || !e) {
      setError('请填写用户 ID 和邮箱');
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      await submitRegistration({ handle: h, email: e, note: note.trim() || undefined });
      setDone(true);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '提交失败，请稍后再试'));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className="login">
      <div className="login__card">
        <div className="login__brand">
          <span className="login__mark" aria-hidden="true">
            ♫
          </span>
          <span>个人音乐站</span>
        </div>

        {closed ? (
          <>
            <h1>当前未开放注册</h1>
            <p className="login__brand__sub">
              站点暂时关闭了自助注册，请联系管理员创建账号。
            </p>
            <Link to="/login" className="btn btn--primary btn--block">
              返回登录
            </Link>
          </>
        ) : done ? (
          <>
            <h1>申请已提交</h1>
            <p className="login__brand__sub">
              管理员收到通知后会审核你的申请。通过后就可以用邮箱 <strong>{email.trim()}</strong>{' '}
              的验证码登录，再在「设置 → 账号」里设置密码。
            </p>
            <Link to="/login" className="btn btn--primary btn--block">
              返回登录
            </Link>
          </>
        ) : (
          <>
            <h1>申请注册</h1>
            <p className="login__brand__sub">
              填写邮箱和你想要的用户 ID，提交后会通知所有管理员审核。
            </p>

            <form className="form" onSubmit={handleSubmit}>
              <label className="field">
                <span className="field__label">用户 ID</span>
                <input
                  className="input"
                  autoComplete="username"
                  placeholder="例如 lycarus"
                  value={handle}
                  onChange={(event) => setHandle(event.target.value)}
                  disabled={submitting}
                  maxLength={32}
                  required
                />
                <span className="field__hint">{HANDLE_HINT}</span>
              </label>

              <label className="field">
                <span className="field__label">邮箱</span>
                <input
                  className="input"
                  type="email"
                  inputMode="email"
                  autoComplete="email"
                  placeholder="you@example.com"
                  value={email}
                  onChange={(event) => setEmail(event.target.value)}
                  disabled={submitting}
                  required
                />
                <span className="field__hint">用来接收审核结果通知，也是登录用的验证码收件地址。</span>
              </label>

              <label className="field">
                <span className="field__label">留言（可选）</span>
                <input
                  className="input"
                  placeholder="简单介绍下自己，方便管理员判断"
                  value={note}
                  onChange={(event) => setNote(event.target.value)}
                  disabled={submitting}
                  maxLength={200}
                />
              </label>

              <button className="btn btn--primary btn--block" type="submit" disabled={submitting}>
                {submitting ? '提交中…' : '提交申请'}
              </button>
            </form>

            {error && (
              <p className="form__error" role="alert">
                {error}
              </p>
            )}

            <p className="login__hint">
              已经有账号了？{' '}
              <Link to="/login" className="link">
                去登录
              </Link>
            </p>
            <p className="login__hint">审核通过前不会创建任何账号。</p>
          </>
        )}
      </div>
    </div>
  );
}
