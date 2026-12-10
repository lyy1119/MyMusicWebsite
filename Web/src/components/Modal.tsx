import { useEffect, useRef, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Icon } from './Icon';

interface ModalProps {
  title: string;
  onClose: () => void;
  children: ReactNode;
  /** 底部操作区（按钮等） */
  footer?: ReactNode;
  /** 挡住关闭（提交中） */
  busy?: boolean;
  /**
   * 是否允许点击遮罩关闭。默认 false：
   * 在框内按下、拖到框外松开时，浏览器会把 click 派发到遮罩上，
   * 若允许点遮罩关闭，就会出现「拖一下表单就被关掉」的误操作。
   * 需要这种行为的弹层可以显式开启。
   */
  dismissOnBackdrop?: boolean;
}

/**
 * 极简弹层：遮罩 + 居中小卡片，移动端从底部贴合。
 * 只在打开时渲染；默认只能通过右上角 × 或 Esc 关闭。
 */
export function Modal({
  title,
  onClose,
  children,
  footer,
  busy,
  dismissOnBackdrop = false,
}: ModalProps) {
  const cardRef = useRef<HTMLDivElement | null>(null);

  // 只在打开/关闭时处理滚动锁与初始焦点：
  // 父级（如播放页）频繁重渲染时不能重复 focus，否则会打断输入
  useEffect(() => {
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    cardRef.current?.focus();
    return () => {
      document.body.style.overflow = previousOverflow;
    };
  }, []);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !busy) onClose();
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [busy, onClose]);

  // 必须 portal 到 body：祖先若有 transform（例如卡片 :active 的 scale），
  // position: fixed 会退化成相对该祖先定位，表现就是点一下弹层「闪一下」。
  return createPortal(
    <div
      className="modal"
      role="presentation"
      onClick={(event) => {
        if (!dismissOnBackdrop || busy) return;
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div
        className="modal__card"
        role="dialog"
        aria-modal="true"
        aria-label={title}
        tabIndex={-1}
        ref={cardRef}
        onClick={(event) => event.stopPropagation()}
      >
        <div className="modal__head">
          <h2 className="modal__title">{title}</h2>
          <button
            type="button"
            className="icon-btn"
            aria-label="关闭"
            onClick={onClose}
            disabled={busy}
          >
            <Icon name="close" size={16} />
          </button>
        </div>
        <div className="modal__body">{children}</div>
        {footer && <div className="modal__foot">{footer}</div>}
      </div>
    </div>,
    document.body,
  );
}

interface ConfirmDialogProps {
  title: string;
  message: string;
  confirmLabel?: string;
  danger?: boolean;
  busy?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

/** 危险操作二次确认（删除条目 / 删除歌单等）。 */
export function ConfirmDialog({
  title,
  message,
  confirmLabel = '确认',
  danger,
  busy,
  onConfirm,
  onCancel,
}: ConfirmDialogProps) {
  return (
    <Modal
      title={title}
      onClose={onCancel}
      busy={busy}
      footer={
        <>
          <button type="button" className="btn btn--ghost" onClick={onCancel} disabled={busy}>
            取消
          </button>
          <button
            type="button"
            className={`btn ${danger ? 'btn--danger' : 'btn--primary'}`}
            onClick={onConfirm}
            disabled={busy}
          >
            {busy ? '处理中…' : confirmLabel}
          </button>
        </>
      }
    >
      <p className="modal__text">{message}</p>
    </Modal>
  );
}
