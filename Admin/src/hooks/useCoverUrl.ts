import { useEffect, useState } from 'react';
import { fetchEntryCover, type CoverSize } from '../api/entries';

/**
 * 封面接口需要 Bearer，不能直接给 <img src>，所以用 axios 取 blob 再转 objectURL。
 *
 * 同一个封面可能在列表多行、详情抽屉里同时出现：这里用模块级缓存 + 引用计数，
 * 保证同一路径只发一次请求，并在最后一个使用者卸载后才 revoke。
 */
interface CoverCacheEntry {
  refs: number;
  objectUrl: string | null;
  promise: Promise<string>;
}

const coverCache = new Map<string, CoverCacheEntry>();

function acquireCover(key: string, entryId: string, size: CoverSize): Promise<string> {
  const cached = coverCache.get(key);
  if (cached) {
    cached.refs += 1;
    return cached.promise;
  }

  const entry: CoverCacheEntry = {
    refs: 1,
    objectUrl: null,
    promise: Promise.resolve(''),
  };

  entry.promise = fetchEntryCover(entryId, size)
    .then((blob) => {
      const objectUrl = URL.createObjectURL(blob);
      // 请求返回前所有使用者都已卸载：立即回收，避免泄漏。
      const current = coverCache.get(key);
      if (current !== entry || current.refs <= 0) {
        URL.revokeObjectURL(objectUrl);
        if (current === entry) coverCache.delete(key);
        throw new Error('COVER_RELEASED');
      }
      entry.objectUrl = objectUrl;
      return objectUrl;
    })
    .catch((error: unknown) => {
      // 404（没有封面）与网络错误都不缓存，下次挂载可以重试。
      if (coverCache.get(key) === entry) coverCache.delete(key);
      throw error;
    });

  coverCache.set(key, entry);
  return entry.promise;
}

function releaseCover(key: string): void {
  const entry = coverCache.get(key);
  if (!entry) return;

  entry.refs = Math.max(0, entry.refs - 1);
  if (entry.refs > 0) return;

  coverCache.delete(key);
  if (entry.objectUrl) {
    URL.revokeObjectURL(entry.objectUrl);
    entry.objectUrl = null;
  }
}

/**
 * 返回可直接用于 <img src> 的封面 objectURL；没有封面或加载失败时为 null。
 *
 * `coverPath` 取 MediaEntrySummary.cover_url：为空表示无封面，不发请求；
 * 同时充当缓存键，封面被替换后路径变化会重新加载。
 */
export function useCoverUrl(
  entryId: string | null | undefined,
  coverPath: string | null | undefined,
  size: CoverSize = 'small',
): string | null {
  const [url, setUrl] = useState<string | null>(null);

  useEffect(() => {
    if (!entryId || !coverPath) {
      setUrl(null);
      return;
    }

    const key = `${coverPath}|${size}`;
    let active = true;
    setUrl(null);

    acquireCover(key, entryId, size)
      .then((objectUrl) => {
        if (active) setUrl(objectUrl);
      })
      .catch(() => {
        if (active) setUrl(null);
      });

    return () => {
      active = false;
      releaseCover(key);
    };
  }, [entryId, coverPath, size]);

  return url;
}
