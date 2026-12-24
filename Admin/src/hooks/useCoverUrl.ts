import type { MediaEntrySummary } from '../api/types';
import { tokenStore } from '../auth/token';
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

function releaseCover(key: string, promise: Promise<string>): void {
  const entry = coverCache.get(key);
  // 旧请求失败后，同键可能已创建新的缓存项。
  if (entry?.promise !== promise) return;

  entry.refs = Math.max(0, entry.refs - 1);
  if (entry.refs > 0) return;

  coverCache.delete(key);
  if (entry.objectUrl) {
    URL.revokeObjectURL(entry.objectUrl);
    entry.objectUrl = null;
  }
}

// cover_url 在换图后不变。文件标识决定本次应复用哪一张图。
export function useCoverUrl(entry: MediaEntrySummary, size: CoverSize = 'small'): string | null {
  const { id, cover_url, relations } = entry;
  const version = relations?.find((row) => row.role === 'cover_' + size)?.file.id
    ?? relations?.find((row) => row.role === 'cover_large')?.file.id;
  const key = cover_url ? [tokenStore.generation(), id, size, version].join('|') : null;
  const [image, setImage] = useState<{ key: string; url: string } | null>(null);

  useEffect(() => {
    if (!key) return;
    let active = true;
    setImage(null);

    const pending = acquireCover(key, id, size);
    pending
      .then((objectUrl) => {
        if (active) setImage({ key, url: objectUrl });
      })
      .catch(() => {
        if (active) setImage(null);
      });

    return () => {
      active = false;
      releaseCover(key, pending);
    };
  }, [id, key, size]);

  return image?.key === key ? image.url : null;
}
