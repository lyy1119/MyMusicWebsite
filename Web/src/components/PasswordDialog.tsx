import { useState, type FormEvent } from 'react';
import { requestEmailCodeFor, setPassword } from '../api/auth';
import { getErrorMessage } from '../utils/problem';
import { Modal } from './Modal';

interface PasswordDialogProps {
  email: string;
  /** 是否已设置过密码（决定文案与是否提供「删除密码」） */
  hasPassword: boolean;
  onClose: () => void;
  onSaved: (hasPassword: boolean) => void;
}

/**
 * 设置 / 修改 / 删除登录密码。
 * 安全要求：任何密码变更都必须先通过邮箱验证码二次校验（Readme 1.2）。
 */
export function PasswordDialog({ email, hasPassword, onClose, onSaved }: PasswordDialogProps) {
  const [code, setCode] = useState('');
  const [password, setPasswordInput] = useState('');
  const [confirm, setConfirm] = useState('');
  const [sending, setSending] = useState(false);
  const [sent, setSent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleSendCode() {
    if (sending) return;
    setSending(true);
    setError(null);
    try {
      await requestEmailCodeFor(email, 'password_change');
      setSent(true);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '验证码发送失败'));
    } finally {
      setSending(false);
    }
  }

  async function submit(nextPassword: string) {
    if (busy) return;
    if (!code.trim()) {
      setError('请先填写邮箱验证码');
      return;
    }
    if (nextPassword && nextPassword.length < 8) {
      setError('密码至少 8 个字符');
      return;
    }
    if (nextPassword && nextPassword !== confirm) {
      setError('两次输入的密码不一致');
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const result = await setPassword({ code: code.trim(), newPassword: nextPassword });
      onSaved(result.has_password);
    } catch (err: unknown) {
      setError(getErrorMessage(err, '保存失败'));
    } finally {
      setBusy(false);
    }
  }

  function handleSubmit(event: FormEvent) {
    event.preventDefault();
    void submit(password);
  }

  return (
    <Modal
      title={hasPassword ? '修改登录密码' : '设置登录密码'}
      onClose={onClose}
      busy={busy}
      footer={
        <>
          <button type="button" className="btn btn--ghost" onClick={onClose} disabled={busy}>
            关闭
          </button>
          {hasPassword && (
            <button
              type="button"
              className="btn btn--danger"
              onClick={() => void submit('')}
              disabled={busy}
            >
              删除密码
            </button>
          )}
          <button type="button" className="btn btn--primary" onClick={() => void submit(password)} disabled={busy}>
            {busy ? '保存中…' : hasPassword ? '修改密码' : '设置密码'}
          </button>
        </>
      }
    >
      <form className="form" onSubmit={handleSubmit}>
        <p className="modal__text">
          为了账号安全，修改密码前需要邮箱验证码二次校验。验证码会发送到{' '}
          <strong>{email}</strong>。
        </p>

        <div className="field">
          <span className="field__label">邮箱验证码</span>
          <div className="field__inline">
            <input
              className="input"
              value={code}
              inputMode="numeric"
              maxLength={6}
              placeholder="6 位数字"
              onChange={(event) => setCode(event.target.value.replace(/\D/g, ''))}
              disabled={busy}
            />
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={() => void handleSendCode()}
              disabled={sending || busy}
            >
              {sending ? '发送中…' : sent ? '重新发送' : '获取验证码'}
            </button>
          </div>
        </div>

        <label className="field">
          <span className="field__label">新密码</span>
          <input
            className="input"
            type="password"
            value={password}
            autoComplete="new-password"
            placeholder="至少 8 个字符"
            onChange={(event) => setPasswordInput(event.target.value)}
            disabled={busy}
          />
        </label>

        <label className="field">
          <span className="field__label">确认新密码</span>
          <input
            className="input"
            type="password"
            value={confirm}
            autoComplete="new-password"
            onChange={(event) => setConfirm(event.target.value)}
            disabled={busy}
          />
        </label>

        {error && <p className="form__error">{error}</p>}
        <p className="field__hint">
          密码仅用于登录，建议使用与其它站点不同的密码；也可以随时删除密码，改为只用邮箱验证码登录。
        </p>
      </form>
    </Modal>
  );
}
