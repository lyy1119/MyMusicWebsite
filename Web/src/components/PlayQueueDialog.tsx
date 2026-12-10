import { REPEAT_LABELS, cycleRepeatMode, removeFromQueue, resume, usePlayer } from '../player';
import { formatDuration, kindLabel } from '../utils/format';
import { Icon } from './Icon';
import { Modal } from './Modal';

const REPEAT_ICONS = {
  single: 'single-play',
  sequential: 'play-list',
  all: 'repeat',
  shuffle: 'shuffle',
  one: 'repeat-one',
} as const;

interface PlayQueueDialogProps {
  onClose: () => void;
  /** 点条目：切到该下标（由播放页负责标记「自动换曲」） */
  onSelect: (index: number) => void;
}

/**
 * 「当前歌单」弹层：只读本地播放器队列（临时队列，不落库）。
 * 每行可以移除；点行跳到那一首播放。
 */
export function PlayQueueDialog({ onClose, onSelect }: PlayQueueDialogProps) {
  const { queue, index, playing, repeatMode } = usePlayer();

  /** 点行：当前项只是恢复播放，其它项切歌；两种都顺手关掉弹层。 */
  function pick(itemIndex: number) {
    if (itemIndex === index) {
      if (!playing) resume();
      onClose();
      return;
    }
    onClose();
    onSelect(itemIndex);
  }

  return (
    <Modal title="当前歌单" onClose={onClose}>
      <div className="queue-modal__head">
        <span className="page__sub">
          {queue.length > 0 ? `共 ${queue.length} 首 · 临时队列，仅本次会话有效` : '队列为空'}
        </span>
        <button
          type="button"
          className="repeat-btn"
          aria-label={`循环方式：${REPEAT_LABELS[repeatMode]}，点击切换`}
          onClick={() => cycleRepeatMode()}
        >
          <Icon name={REPEAT_ICONS[repeatMode]} size={16} />
          {REPEAT_LABELS[repeatMode]}
        </button>
      </div>

      {queue.length === 0 ? (
        <p className="modal__text">
          当前没有播放队列。可以从媒体库点「＋」把条目加入当前播放列表，或在播放页点「下一首」。
        </p>
      ) : (
        <ol className="queue__list queue__list--modal">
          {queue.map((item, itemIndex) => (
            <li className="queue__item" key={`${item.id}-${itemIndex}`}>
              <button
                type="button"
                className={`queue__row${itemIndex === index ? ' is-active' : ''}`}
                aria-current={itemIndex === index ? 'true' : undefined}
                onClick={() => pick(itemIndex)}
              >
                <span className="queue__index">{itemIndex + 1}</span>
                <span className="queue__text">
                  <span className="queue__title">{item.title}</span>
                  <span className="queue__sub">
                    {item.artist || '未知艺术家'} · {kindLabel(item.kind)}
                  </span>
                </span>
                <span className="queue__dur">{formatDuration(item.duration_ms)}</span>
              </button>
              <button
                type="button"
                className="icon-btn icon-btn--tiny icon-btn--danger queue__del"
                aria-label={`从当前歌单移除 ${item.title}`}
                onClick={() => removeFromQueue(itemIndex)}
              >
                <Icon name="trash" size={15} />
              </button>
            </li>
          ))}
        </ol>
      )}
    </Modal>
  );
}
