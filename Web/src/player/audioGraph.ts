import type { AudioProcessingParams } from './types';
import { validGain } from './metadata';
import { activeEl } from './media';

/* ------------------------------ 声音平衡（Web Audio GainNode） ------------------------------ */

let audioCtx: AudioContext | null = null;
const gainNodes = new WeakMap<HTMLMediaElement, GainNode>();

/**
 * 给媒体元素接上 Web Audio：MediaElementSource → GainNode → destination。
 * 每个元素只能创建一次 MediaElementSource，所以用 WeakMap 记住已建好的节点。
 */
function ensureGainGraph(el: HTMLMediaElement): GainNode | null {
  try {
    if (!audioCtx) {
      const Ctor =
        window.AudioContext ??
        (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
      if (!Ctor) return null;
      audioCtx = new Ctor();
    }
    let node = gainNodes.get(el);
    if (!node) {
      const source = audioCtx.createMediaElementSource(el);
      node = audioCtx.createGain();
      node.gain.value = 1;
      source.connect(node);
      node.connect(audioCtx.destination);
      gainNodes.set(el, node);
    }
    // 浏览器自动播放策略要求用户手势后才能出声：每次使用时尝试恢复
    if (audioCtx.state === 'suspended') void audioCtx.resume().catch(() => undefined);
    return node;
  } catch {
    // 不支持 Web Audio 或创建失败：退化为不做增益的原始播放
    return null;
  }
}

/** 应用声音平衡增益（线性振幅，缺省 1）：作用于当前正在使用的媒体元素。 */
export function applyAudioParams({ gain }: AudioProcessingParams): void {
  const value = validGain(gain);
  const node = ensureGainGraph(activeEl());
  if (node) node.gain.value = value;
}
