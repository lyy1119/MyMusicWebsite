/**
 * 临时「播放意图」：点击「播放 / 看 MV / 继续播放」这类明确要播放的入口时，
 * 先记下目标条目，由播放页在加载该条目时消费掉。
 * 用模块变量而不是路由 state，是为了让浏览器前进/后退回到播放页时不再自动播放。
 */
let playIntent: { entryId: string; at: number } | null = null;

export function requestPlayIntent(entryId: string): void {
  playIntent = { entryId, at: Date.now() };
}

export function consumePlayIntent(entryId: string): boolean {
  const intent = playIntent;
  playIntent = null;
  if (!intent || intent.entryId !== entryId) return false;
  // 超过 10 秒的意图视为过期（比如跳转被中途取消）
  return Date.now() - intent.at < 10000;
}

/** 刚由队列切换到的曲目（10 秒内）——此时不该再拿历史续播点去 seek。 */
const freshStartAt = new Map<string, number>();
export function playerStartsTrackFresh(trackId: string): boolean {
  const at = freshStartAt.get(trackId);
  return at !== undefined && Date.now() - at < 10_000;
}

export function markStart(trackId: string, fresh: boolean): void {
  if (fresh) freshStartAt.set(trackId, Date.now());
  else freshStartAt.delete(trackId);
}
