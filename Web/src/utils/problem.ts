import axios from 'axios';
import type { Problem } from '../api/types';

/** 把后端 application/problem+json 转成一行可展示的中文错误。 */
export function getErrorMessage(error: unknown, fallback = '请求失败'): string {
  if (axios.isAxiosError(error)) {
    const data = error.response?.data as Problem | string | undefined;

    if (data && typeof data === 'object') {
      const title = typeof data.title === 'string' ? data.title.trim() : '';
      const detail = typeof data.detail === 'string' ? data.detail.trim() : '';
      const parts: string[] = [];
      if (title) parts.push(title);
      if (detail && detail !== title) parts.push(detail);
      const fieldError = Array.isArray(data.errors) ? data.errors[0] : undefined;
      const fieldMessage = fieldError?.message?.trim();
      if (fieldMessage && !parts.includes(fieldMessage)) {
        const field = fieldError?.field?.trim();
        parts.push(field ? `${field}：${fieldMessage}` : fieldMessage);
      }
      if (parts.length > 0) return parts.join('；');
    }

    if (typeof data === 'string' && data.trim()) return data.trim();
    if (!error.response) return '网络异常，请检查后端服务或网络连接';
    if (error.response.status === 401) return '登录已失效，请重新登录';
    if (error.response.status === 403) return '没有权限执行此操作';
    if (error.response.status === 404) return '内容不存在或已被删除';
    if (error.response.status === 413) return '文件超出大小或配额限制';
    return `${fallback}（HTTP ${error.response.status}）`;
  }

  if (error instanceof Error && error.message) return error.message;
  return fallback;
}
