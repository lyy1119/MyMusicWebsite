import { Upload } from 'tus-js-client';
import { tokenStore } from '../auth/token';
import { API_BASE, api, refreshSession } from './client';
import type { FilePage, UploadResponse, UploadResult } from './types';

import { tusOptions, uploadForm } from '../../../Shared/upload';
export { DIRECT_UPLOAD_LIMIT as SMALL_UPLOAD_LIMIT } from '../../../Shared/upload';

/** tus 建议分片大小：8 MB。 */
export const TUS_CHUNK_SIZE = 8 * 1024 * 1024;

/** 小文件单次上传（≤ 32 MB），支持进度回调与取消。 */
export async function uploadSmall(
  file: File,
  onProgress?: (uploadedBytes: number, totalBytes: number) => void,
  signal?: AbortSignal,
): Promise<UploadResponse> {
  const form = uploadForm(file);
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
export async function getUploadResult(uploadId: string, signal?: AbortSignal): Promise<UploadResult> {
  const { data } = await api.get<UploadResult>(
    `/media/uploads/${encodeURIComponent(uploadId)}/result`, { signal },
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

/**
 * 创建 tus 1.0 分片上传实例。
 * 注意：所有请求（创建、HEAD、PATCH）的 Bearer token 只在 onBeforeRequest 里设置一次；
 * 千万不要再用 headers 选项传 Authorization，否则浏览器会发成 "Bearer a, Bearer b"。
 */
export function createTusUpload(file: File, handlers: TusUploadHandlers = {}): Upload {
  let upload: Upload;
  upload = new Upload(file, {
    endpoint: `${API_BASE}/media/uploads`,
    uploadUrl: handlers.uploadUrl ?? undefined,
    chunkSize: TUS_CHUNK_SIZE,
    uploadSize: file.size,
    retryDelays: [0, 1000, 3000, 5000, 10000],
    ...tusOptions(file, tokenStore, refreshSession, 30),
    storeFingerprintForResuming: true,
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
