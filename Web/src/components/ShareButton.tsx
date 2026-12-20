import { useState } from 'react';
import type { Visibility } from '../api/types';
import { Icon } from './Icon';

interface ShareButtonProps {
  entryId: string;
  visibility: Visibility;
  /** 紧凑模式（卡片/列表行里用图标按钮） */
  compact?: boolean;
}

/** 复制分享链接到剪贴板；私有条目不可分享（按钮置灰）。 */
async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // 回退到 execCommand
  }
  try {
    const area = document.createElement('textarea');
    area.value = text;
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(area);
    return ok;
  } catch {
    return false;
  }
}

/**
 * 分享按钮：共享/公开条目可复制「大播放页」链接；
 * 私有条目不可分享，按钮置灰并说明原因。
 */
export function ShareButton({ entryId, visibility, compact = false }: ShareButtonProps) {
  const [state, setState] = useState<'idle' | 'done' | 'fail'>('idle');
  const shareable = visibility !== 'private';
  const hint = shareable
    ? visibility === 'shared'
      ? '复制链接（需要登录才能打开）'
      : '复制链接（游客可直接打开）'
    : '私人作品不可分享，请先把可见性改为仅用户或公开共享';

  async function handleClick() {
    if (!shareable) return;
    const url = `${window.location.origin}/play/${entryId}`;
    const ok = await copyText(url);
    setState(ok ? 'done' : 'fail');
    window.setTimeout(() => setState('idle'), 1800);
  }

  const label = state === 'done' ? '已复制' : state === 'fail' ? '复制失败' : '分享';

  if (compact) {
    return (
      <button
        type="button"
        className="icon-btn"
        aria-label={hint}
        title={hint}
        disabled={!shareable}
        onClick={() => void handleClick()}
      >
        <Icon name={state === 'done' ? 'check' : 'share'} size={16} />
      </button>
    );
  }

  return (
    <button
      type="button"
      className="link-btn"
      aria-label={hint}
      title={hint}
      disabled={!shareable}
      onClick={() => void handleClick()}
    >
      <Icon name={state === 'done' ? 'check' : 'share'} size={15} />{' '}
      {state === 'idle' ? '分享' : label}
    </button>
  );
}
