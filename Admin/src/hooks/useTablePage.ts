import { useCallback, useLayoutEffect, useRef, useState } from 'react';
import { App } from 'antd';
import { ListRequests } from '../../../Shared/requests';
import { getErrorMessage } from '../utils/problem';

export function useTablePage<T>(
  read: () => Promise<{ items: T[]; total: number; pending?: number }>,
  fallback: string,
  enabled = true,
) {
  const { message } = App.useApp();
  const [items, setItems] = useState<T[]>([]);
  const [total, setTotal] = useState(0);
  const [pending, setPending] = useState(0);
  const [loading, setLoading] = useState(false);
  const [requests] = useState(() => new ListRequests());
  const current = useRef<typeof read | null>(null);

  // 异步操作结束时即使调用的是旧回调，也只刷新当前筛选条件。
  const refresh = useCallback(async () => {
    const query = current.current;
    if (!query) return;
    setLoading(true);
    await requests.run(query, {
      success(data) {
        setItems(Array.isArray(data.items) ? data.items : []);
        setTotal(typeof data.total === 'number' ? data.total : 0);
        if (data.pending !== undefined) setPending(data.pending);
      },
      failure(err) {
        setItems([]);
        setTotal(0);
        message.error(getErrorMessage(err, fallback));
      },
      finish: () => setLoading(false),
    });
  }, [requests, fallback, message]);

  useLayoutEffect(() => {
    if (!enabled) {
      setItems([]);
      setTotal(0);
      setLoading(false);
      return;
    }
    current.current = read;
    void refresh();
    return () => {
      current.current = null;
      requests.invalidate();
    };
  }, [enabled, read, refresh, requests]);

  return { items, total, pending, loading, refresh };
}
