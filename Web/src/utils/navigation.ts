import { useCallback } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';

/**
 * 返回上一页：优先使用浏览器历史（等价于 Alt+←），
 * 只有当前是「首个历史条目」（直接打开 / 刷新 / 从外部链接进入）时才回退到指定页面。
 *
 * React Router 对首次加载的路由会给 location.key 赋 'default'，
 * 用它判断有没有可回退的站内历史比 history.length 更可靠。
 */
export function useGoBack(fallback: string) {
  const navigate = useNavigate();
  const location = useLocation();

  return useCallback(() => {
    if (location.key !== 'default' && window.history.length > 1) {
      navigate(-1);
      return;
    }
    navigate(fallback, { replace: true });
  }, [navigate, location.key, fallback]);
}
