import type { LinkedMVSummary } from '../api/types';
import { Cover } from './Cover';
import { Icon } from './Icon';
import { Modal } from './Modal';

interface LinkedMvPickerProps {
  items: LinkedMVSummary[];
  onPick: (mvId: string) => void;
  onClose: () => void;
  /** 弹窗标题文案 */
  title?: string;
}

/**
 * 单歌曲多 MV：点「看 MV」时，如果挂了多个 MV 就弹这个选择框。
 * 只有一个时调用方会直接跳转，不经过这里。
 */
export function LinkedMvPicker({ items, onPick, onClose, title }: LinkedMvPickerProps) {
  return (
    <Modal
      title={title ?? '选择 MV'}
      onClose={onClose}
      footer={
        <button type="button" className="btn btn--ghost" onClick={onClose}>
          关闭
        </button>
      }
    >
      <ul className="mv-picker">
        {items.map((mv) => (
          <li key={mv.id}>
            <button
              type="button"
              className="mv-picker__item"
              onClick={() => onPick(mv.id)}
            >
              <Cover entryId={mv.id} title={mv.title} size="small" className="mv-picker__cover" />
              <span className="mv-picker__text">
                <span className="mv-picker__title">{mv.title}</span>
                <span className="mv-picker__sub">
                  {mv.artist || '未知艺术家'}
                  {mv.video_label ? ` · ${mv.video_label}` : ''}
                </span>
              </span>
              <Icon name="chevron-left" size={18} className="mv-picker__arrow" />
            </button>
          </li>
        ))}
      </ul>
    </Modal>
  );
}
