import { Upload } from 'tus-js-client';
import { tokenStore } from '../auth/token';
import { API_BASE, api, refreshSession } from './client';
import type { FilePage, UploadResponse, UploadResult } from './types';

/** 后端单次 multipart 上传上限：32 MB。 */
export const SMALL_UPLOAD_LIMIT = 32 * 1024 * 1024;
/** tus 建议分片大小：8 MB。 */
export const TUS_CHUNK_SIZE = 8 * 1024 * 1024;

/** 小文件单次上传（≤ 32 MB），支持进度回调与取消。 */
export async function uploadSmall(
  file: File,
  onProgress?: (uploadedBytes: number, totalBytes: number) => void,
  signal?: AbortSignal,
): Promise<UploadResponse> {
  const form = new FormData();
  form.append('file', file, file.name);

  const { data } = await api.post<UploadResponse>('/media/upload', form, {
    // 大文件上传可能超过默认 20 秒，交给调用方取消即可。
    timeout: 0,
    signal,
    onUploadProgress: (event) => {
      const total = event.total && event.total > 0 ? event.total : file.size;
      onProgress?.(event.loaded, total);
    },
  });

  return data;
}

/** 我上传过的文件（分页）。 */
export async function listFiles(page = 1, pageSize = 20): Promise<FilePage> {
  const { data } = await api.get<FilePage>('/media/files', {
    params: { page, page_size: pageSize },
  });
  return data;
}

/** 查询 tus 上传的收尾结果（哈希、探测、去重与入库是异步的）。 */
export async function getUploadResult(uploadId: string): Promise<UploadResult> {
  const { data } = await api.get<UploadResult>(
    `/media/uploads/${encodeURIComponent(uploadId)}/result`,
  );
  return data;
}

export interface TusUploadHandlers {
  /** 续传地址；暂停后用上次保存的 uploadUrl 继续。 */
  uploadUrl?: string | null;
  onProgress?: (uploadedBytes: number, totalBytes: number) => void;
  onSuccess?: () => void;
  onError?: (error: Error) => void;
  onUploadUrlAvailable?: (url: string) => void;
}

function detectKindHint(file: File): 'audio' | 'video' | 'image' | 'lyrics' | undefined {
  const type = file.type.toLowerCase();
  const name = file.name.toLowerCase();

  if (type.startsWith('audio/')) return 'audio';
  if (type.startsWith('video/')) return 'video';
  if (type.startsWith('image/')) return 'image';
  if (type === 'application/lrc' || name.endsWith('.lrc')) return 'lyrics';
  if (type === 'text/plain' && name.endsWith('.txt')) return 'lyrics';
  return undefined;
}

/** access token 是 JWT：在过期前一小段时间内主动刷新，避免长时间分片上传中途 401。 */
function tokenExpiresSoon(token: string, skewSeconds = 30): boolean {
  const parts = token.split('.');
  if (parts.length !== 3) return false;

  try {
    const normalized = parts[1].replace(/-/g, '+').replace(/_/g, '/');
    const padded = normalized.padEnd(Math.ceil(normalized.length / 4) * 4, '=');
    const payload = JSON.parse(atob(padded)) as { exp?: number };
    return typeof payload.exp === 'number' && payload.exp * 1000 <= Date.now() + skewSeconds * 1000;
  } catch {
    return false;
  }
}

/**
 * 创建 tus 1.0 分片上传实例。
 * 注意：所有请求（创建、HEAD、PATCH）的 Bearer token 只在 onBeforeRequest 里设置一次；
 * 千万不要再用 headers 选项传 Authorization，否则浏览器会发成 "Bearer a, Bearer b"。
 */
export function createTusUpload(file: File, handlers: TusUploadHandlers = {}): Upload {
  const kindHint = detectKindHint(file);
  const metadata: Record<string, string> = { filename: file.name };
  if (kindHint) metadata.kind_hint = kindHint;

  let upload: Upload;
  upload = new Upload(file, {
    endpoint: `${API_BASE}/media/uploads`,
    uploadUrl: handlers.uploadUrl ?? undefined,
    chunkSize: TUS_CHUNK_SIZE,
    uploadSize: file.size,
    retryDelays: [0, 1000, 3000, 5000, 10000],
    // 注意：不要再用 headers 选项传 Authorization。
    // tus-js-client 的 XHR 适配层会把每个 setHeader 直接写进 xhr.setRequestHeader，
    // 同名头在浏览器里是「追加」而非覆盖，最终发出去会变成
    // "Bearer a, Bearer b"，服务端解析失败并返回 401（看起来像登录过期）。
    // 认证头统一由下面的 onBeforeRequest 设置，保证只有一份。
    metadata,
    // 续传由页面保存 uploadUrl 后显式传入，成功后移除本地指纹。
    storeFingerprintForResuming: true,
    removeFingerprintOnSuccess: true,
    // 上传过程可能持续很久，每次请求前都取当前 access token（必要时先刷新）。
    onBeforeRequest: async (request) => {
      let current = tokenStore.getAccessToken();
      if (current && tokenExpiresSoon(current)) {
        try {
          current = await refreshSession();
        } catch {
          // 刷新失败时继续用过旧令牌请求，由服务端返回 401 并触发页面错误提示。
        }
      }
      if (current) request.setHeader('Authorization', `Bearer ${current}`);
    },
    onProgress: (uploadedBytes, totalBytes) => {
      handlers.onProgress?.(uploadedBytes, totalBytes);
    },
    onSuccess: () => {
      handlers.onSuccess?.();
    },
    onError: (error) => {
      handlers.onError?.(error);
    },
    onUploadUrlAvailable: () => {
      if (upload.url) handlers.onUploadUrlAvailable?.(upload.url);
    },
  });

  return upload;
}
