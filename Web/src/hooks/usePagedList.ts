import { useLayoutEffect, useRef, useState } from 'react';
import { ListRequests } from '../../../Shared/requests';
import { getErrorMessage } from '../utils/problem';

interface Page<T> { items: T[]; total: number }

/** read 用 useCallback 绑定查询条件。条件改变、刷新或卸载后，旧分页不再写入。 */
export function usePagedList<T>(
  read: (page: number) => Promise<Page<T>>,
  fallback: string,
  enabled = true,
) {
  const [items, setItems] = useState<T[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(enabled);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [requests] = useState(() => new ListRequests());
  const [revision, setRevision] = useState(0);
  const page = useRef(0);

  useLayoutEffect(() => {
    page.current = 0;
    setItems([]);
    setTotal(0);
    setError(null);
    setLoading(enabled);
    setLoadingMore(false);
    if (!enabled) return;
    void requests.run(() => read(1), {
      success(data) {
        page.current = 1;
        setItems(data.items);
        setTotal(data.total);
      },
      failure: (err) => setError(getErrorMessage(err, fallback)),
      finish: () => setLoading(false),
    });
    return () => requests.invalidate();
  }, [read, requests, fallback, enabled, revision]);

  function loadMore() {
    if (loading || loadingMore || items.length >= total || !enabled) return;
    const next = page.current + 1;
    setLoadingMore(true);
    setError(null);
    return requests.run(() => read(next), {
      success(data) {
        page.current = next;
        setItems((current) => [...current, ...data.items]);
        setTotal(data.total);
      },
      failure: (err) => setError(getErrorMessage(err, '加载更多失败')),
      finish: () => setLoadingMore(false),
    }, 'append');
  }

  // 插入或删除会改变后续所有分页的偏移量，从第一页重新读取。
  function refresh() {
    requests.invalidate();
    setRevision((value) => value + 1);
  }

  return { items, setItems, total, loading, loadingMore, error, setError, loadMore, refresh };
}
