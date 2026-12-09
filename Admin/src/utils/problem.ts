import axios from 'axios';
import type { Problem } from '../api/types';

/**
 * 把后端 application/problem+json 转换成适合 antd message 展示的字符串。
 * 优先展示 title，再拼接 detail / 首个字段错误。
 */
export function getErrorMessage(error: unknown, fallback = '请求失败'): string {
  if (axios.isAxiosError(error)) {
    const data = error.response?.data as Problem | string | undefined;

    if (data && typeof data === 'object') {
      const title = typeof data.title === 'string' ? data.title.trim() : '';
      const detail = typeof data.detail === 'string' ? data.detail.trim() : '';
      const parts: string[] = [];

      if (title) parts.push(title);
      if (detail && detail !== title) parts.push(detail);

      const firstFieldError = Array.isArray(data.errors) ? data.errors[0] : undefined;
      const fieldMessage = firstFieldError?.message?.trim();
      if (fieldMessage && !parts.includes(fieldMessage)) {
        const field = firstFieldError?.field?.trim();
        parts.push(field ? `${field}：${fieldMessage}` : fieldMessage);
      }

      if (parts.length > 0) return parts.join('；');
    }

    if (typeof data === 'string' && data.trim()) {
      return data.trim();
    }

    if (!error.response) {
      return '网络错误，请确认后端服务已启动或网络可用';
    }

    return `${fallback}（HTTP ${error.response.status}）`;
  }

  if (error instanceof Error && error.message) {
    return error.message;
  }

  return fallback;
}
