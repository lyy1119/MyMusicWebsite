/**
 * LRC 歌词解析：支持 [mm:ss.xx] / [mm:ss] / [mm:ss:xx]、一行多个时间戳、[offset:±ms]。
 *
 * 同一时间戳的多行（双语/合唱/罗马音的通行写法）会合并成一个「歌词块」，
 * 渲染时整块一起高亮——这也是主流播放器对标准 LRC 的处理方式。
 */

export interface LyricBlock {
  /** 起始时间，单位秒 */
  time: number;
  /** 同一时刻的多行文本（通常 1 行；双语/合唱时可能是 2-3 行） */
  texts: string[];
}

export interface ParsedLyrics {
  blocks: LyricBlock[];
  meta: Record<string, string>;
}

const TIME_TAG = /\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]/g;
const META_TAG = /^\[([a-zA-Z#]+):(.*)\]$/;

function toSeconds(minutes: string, seconds: string, fraction?: string): number {
  let ms = 0;
  if (fraction) {
    ms = fraction.length === 1 ? Number(fraction) * 100 : fraction.length === 2 ? Number(fraction) * 10 : Number(fraction);
  }
  return Number(minutes) * 60 + Number(seconds) + ms / 1000;
}

export function parseLrc(raw: string): ParsedLyrics {
  const meta: Record<string, string> = {};
  const lines: { time: number; text: string }[] = [];
  let offsetSeconds = 0;

  for (const rawLine of raw.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;

    const metaMatch = META_TAG.exec(line);
    if (metaMatch) {
      const key = metaMatch[1].toLowerCase();
      const value = metaMatch[2].trim();
      meta[key] = value;
      if (key === 'offset') {
        const offset = Number(value);
        if (Number.isFinite(offset)) offsetSeconds = offset / 1000;
      }
      continue;
    }

    const times: number[] = [];
    let text = line;
    // 连续吃掉行首的时间标签
    for (;;) {
      TIME_TAG.lastIndex = 0;
      const match = TIME_TAG.exec(text);
      if (!match || match.index !== 0) break;
      times.push(toSeconds(match[1], match[2], match[3]));
      text = text.slice(match[0].length);
    }
    if (times.length === 0) continue;

    const content = text.trim();
    if (!content) continue; // 纯时间戳的空行只是节拍占位
    for (const time of times) {
      lines.push({ time: Math.max(0, time + offsetSeconds), text: content });
    }
  }

  lines.sort((a, b) => a.time - b.time);

  // 按时间戳合并成块：时间戳完全相同即视为同一句（不设容差，避免误合并）
  const blocks: LyricBlock[] = [];
  for (const line of lines) {
    const last = blocks[blocks.length - 1];
    if (last && last.time === line.time) {
      if (!last.texts.includes(line.text)) last.texts.push(line.text);
    } else {
      blocks.push({ time: line.time, texts: [line.text] });
    }
  }
  return { blocks, meta };
}

/**
 * 歌词切换的提前量（秒）。
 *
 * 屏幕上的文字有约一帧的绘制延迟，完全按时间点切换会显得"慢半拍"，
 * 所以留 50ms 的提前量；比原来的 80ms 更贴近 LRC 时间点。
 */
export const LYRIC_LEAD_SEC = 0.05;

/** 二分找到当前时间对应的歌词块下标；早于第一块返回 -1。 */
export function findActiveBlock(blocks: LyricBlock[], currentSeconds: number): number {
  if (blocks.length === 0) return -1;
  let low = 0;
  let high = blocks.length - 1;
  let answer = -1;
  while (low <= high) {
    const mid = (low + high) >> 1;
    if (blocks[mid].time <= currentSeconds + LYRIC_LEAD_SEC) {
      answer = mid;
      low = mid + 1;
    } else {
      high = mid - 1;
    }
  }
  return answer;
}
