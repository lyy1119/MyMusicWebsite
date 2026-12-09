/** LRC 歌词解析：支持 [mm:ss.xx] / [mm:ss] / [mm:ss:xx]、一行多个时间戳、[offset:±ms]。 */

export interface LrcLine {
  /** 起始时间，单位秒 */
  time: number;
  text: string;
}

export interface ParsedLyrics {
  lines: LrcLine[];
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
  const lines: LrcLine[] = [];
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
  return { lines, meta };
}

/** 二分找到当前时间对应的歌词行下标；早于第一行返回 -1。 */
export function findActiveLine(lines: LrcLine[], currentSeconds: number): number {
  if (lines.length === 0) return -1;
  let low = 0;
  let high = lines.length - 1;
  let answer = -1;
  while (low <= high) {
    const mid = (low + high) >> 1;
    if (lines[mid].time <= currentSeconds + 0.08) {
      answer = mid;
      low = mid + 1;
    } else {
      high = mid - 1;
    }
  }
  return answer;
}
