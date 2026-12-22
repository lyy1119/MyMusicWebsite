import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Link, Navigate, useLocation, useNavigate } from 'react-router-dom';
import { login as loginRequest, requestEmailCode } from '../api/auth';
import { useAuth } from '../auth/useAuth';
import { VersionFooter } from '../components/VersionFooter';
import { getErrorMessage } from '../utils/problem';

type Tab = 'code' | 'password';

const EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

/** 登录页：邮箱验证码 / 密码两个 Tab，成功后回跳来源页。 */
export function LoginPage() {
  const { status, signIn } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const from = (location.state as { from?: string } | null)?.from || '/';

  const [tab, setTab] = useState<Tab>('code');
  const [email, setEmail] = useState('');
  const [code, setCode] = useState('');
  const [identity, setIdentity] = useState('');
  const [password, setPassword] = useState('');
  const [countdown, setCountdown] = useState(0);
  const [sending, setSending] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const emailRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    emailRef.current?.focus();
  }, []);

  useEffect(() => {
    if (countdown <= 0) return;
    const timer = window.setTimeout(() => setCountdown((value) => value - 1), 1000);
    return () => window.clearTimeout(timer);
  }, [countdown]);

  if (status === 'loading') {
    return (
      <div className="boot" role="status" aria-live="polite">
        <span className="boot__mark" aria-hidden="true">
          ♫
        </span>
        <span className="spinner" aria-hidden="true" />
        <p>正在恢复登录状态…</p>
      </div>
    );
  }

  if (status === 'authenticated') {
    return <Navigate to={from} replace />;
  }

  async function handleSendCode() {
    setError(null);
    setNotice(null);
    const target = email.trim();
    if (!EMAIL_RE.test(target)) {
      setError('请输入有效的邮箱地址');
      return;
    }
    setSending(true);
    try {
      await requestEmailCode(target);
      setCountdown(10); // 与后端重发间隔一致
      setNotice('验证码已发送，请查收邮件（10 分钟内有效）');
    } catch (err) {
      setError(getErrorMessage(err, '验证码发送失败'));
    } finally {
      setSending(false);
    }
  }

  async function handleLogin(event: FormEvent) {
    event.preventDefault();
    setError(null);
    setNotice(null);

    const isCode = tab === 'code';
    const who = isCode ? email.trim() : identity.trim();
    const secret = isCode ? code.trim() : password;

    if (!who) {
      setError(isCode ? '请输入邮箱地址' : '请输入邮箱或 ID');
      return;
    }
    if (!secret) {
      setError(isCode ? '请输入邮箱验证码' : '请输入密码');
      return;
    }

    setSubmitting(true);
    try {
      const response = await loginRequest({
        type: isCode ? 'email_code' : 'password',
        identity: who,
        credential: secret,
      });
      await signIn(response);
      navigate(from, { replace: true });
    } catch (err) {
      setError(getErrorMessage(err, '登录失败，请检查账号或凭据'));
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
          <h1>个人音乐站</h1>
          <p>登录后收听你的音乐收藏</p>
        </div>

        <div className="tabs" role="tablist" aria-label="登录方式">
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'code'}
            className={`tabs__item${tab === 'code' ? ' is-active' : ''}`}
            onClick={() => {
              setTab('code');
              setError(null);
            }}
          >
            邮箱验证码
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'password'}
            className={`tabs__item${tab === 'password' ? ' is-active' : ''}`}
            onClick={() => {
              setTab('password');
              setError(null);
            }}
          >
            密码
          </button>
        </div>

        {tab === 'code' ? (
          <form className="form" onSubmit={handleLogin}>
            <label className="field">
              <span className="field__label">邮箱</span>
              <input
                ref={emailRef}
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
            </label>

            <label className="field">
              <span className="field__label">验证码</span>
              <div className="field__row">
                <input
                  className="input"
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  placeholder="6 位验证码"
                  value={code}
                  onChange={(event) => setCode(event.target.value)}
                  disabled={submitting}
                  maxLength={12}
                  required
                />
                <button
                  type="button"
                  className="btn btn--ghost"
                  onClick={handleSendCode}
                  disabled={sending || countdown > 0 || submitting}
                >
                  {countdown > 0 ? `${countdown}s 后重发` : sending ? '发送中…' : '获取验证码'}
                </button>
              </div>
            </label>

            <button className="btn btn--primary btn--block" type="submit" disabled={submitting}>
              {submitting ? '登录中…' : '登录'}
            </button>
          </form>
        ) : (
          <form className="form" onSubmit={handleLogin}>
            <label className="field">
              <span className="field__label">邮箱或 ID</span>
              <input
                className="input"
                autoComplete="username"
                placeholder="邮箱 / handle"
                value={identity}
                onChange={(event) => setIdentity(event.target.value)}
                disabled={submitting}
                required
              />
            </label>

            <label className="field">
              <span className="field__label">密码</span>
              <input
                className="input"
                type="password"
                autoComplete="current-password"
                placeholder="登录密码"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                disabled={submitting}
                required
              />
            </label>

            <button className="btn btn--primary btn--block" type="submit" disabled={submitting}>
              {submitting ? '登录中…' : '登录'}
            </button>
          </form>
        )}

        {notice && <p className="form__notice">{notice}</p>}
        {error && (
          <p className="form__error" role="alert">
            {error}
          </p>
        )}

        <p className="login__hint">
          还没有账号？{' '}
          <Link to="/register" className="link">
            申请注册
          </Link>
          （提交后由管理员审核）。听众账号也可登录收听。
        </p>
        <VersionFooter />
      </div>
    </div>
  );
}
