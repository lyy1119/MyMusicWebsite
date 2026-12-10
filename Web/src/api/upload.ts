import { Upload as TusUpload, type HttpRequest } from 'tus-js-client';
import { api, absoluteApiUrl } from './client';
import { tokenExpiresAt, tokenStore } from '../auth/token';
import { refreshSession } from './client';
import type { FileRef, MediaEntryCreated, UploadResponse, UploadResult } from './types';

/** 单次 multipart 上限（后端约定 32 MB）。 */
export const DIRECT_UPLOAD_LIMIT = 32 * 1024 * 1024;
/** tus 分片大小：后端建议 5–10 MB。 */
export const TUS_CHUNK_SIZE = 8 * 1024 * 1024;

export type UploadPhase = 'uploading' | 'finalizing';

export interface UploadProgress {
  phase: UploadPhase;
  percent: number;
  bytesSent: number;
  bytesTotal: number;
}

export interface UploadHandle {
  promise: Promise<FileRef>;
  abort: () => void;
}

const AUDIO_EXT = ['mp3', 'flac', 'm4a', 'aac', 'wav', 'ogg', 'opus', 'wma', 'aiff', 'ape'];
const VIDEO_EXT = ['mp4', 'mkv', 'webm', 'mov', 'avi', 'flv', 'm4v', 'ts'];

/** 给后端一个类型提示；最终探测仍由服务端 ffprobe 决定。 */
export function kindHint(file: File): 'audio' | 'video' | 'lyrics' | 'image' | undefined {
  const mime = file.type.toLowerCase();
  if (mime.startsWith('audio/')) return 'audio';
  if (mime.startsWith('video/')) return 'video';
  if (mime.startsWith('image/')) return 'image';
  const ext = file.name.split('.').pop()?.toLowerCase() ?? '';
  if (AUDIO_EXT.includes(ext)) return 'audio';
  if (VIDEO_EXT.includes(ext)) return 'video';
  if (ext === 'lrc' || ext === 'txt') return 'lyrics';
  return undefined;
}

export function shouldUseTus(file: File): boolean {
  return file.size > DIRECT_UPLOAD_LIMIT;
}

/** 小文件：一次 multipart POST /api/media/upload。 */
export function uploadDirect(
  file: File,
  onProgress?: (progress: UploadProgress) => void,
): UploadHandle {
  const controller = new AbortController();
  const form = new FormData();
  form.append('file', file);
  const hint = kindHint(file);
  if (hint) form.append('kind_hint', hint);

  const promise = api
    .post<UploadResponse>('/media/upload', form, {
      // 不要手动设置 Content-Type：交给浏览器生成 multipart boundary
      timeout: 0,
      signal: controller.signal,
      onUploadProgress: (event) => {
        const total = event.total ?? file.size;
        const sent = event.loaded;
        onProgress?.({
          phase: 'uploading',
          percent: total > 0 ? Math.min(99, Math.round((sent / total) * 100)) : 0,
          bytesSent: sent,
          bytesTotal: total,
        });
      },
    })
    .then((response) => {
      onProgress?.({ phase: 'finalizing', percent: 99, bytesSent: file.size, bytesTotal: file.size });
      return response.data.file;
    });

  return {
    promise,
    abort: () => controller.abort(),
  };
}

function uploadIdFromUrl(url: string): string {
  try {
    const parsed = new URL(url, window.location.origin);
    const segments = parsed.pathname.split('/').filter(Boolean);
    return segments[segments.length - 1] ?? '';
  } catch {
    return '';
  }
}

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

/** 轮询 tus 收尾结果，直到 completed / failed / expired。 */
async function waitForUploadResult(uploadId: string): Promise<FileRef> {
  const deadline = Date.now() + 5 * 60 * 1000;
  let lastError = '服务端处理超时，请稍后重试';
  while (Date.now() < deadline) {
    let result: UploadResult;
    try {
      const { data } = await api.get<UploadResult>(`/media/uploads/${encodeURIComponent(uploadId)}/result`);
      result = data;
    } catch {
      // 收尾尚未登记时可能短暂 404，继续等待
      await sleep(1500);
      continue;
    }
    if (result.state === 'completed') {
      if (!result.file) throw new Error('上传完成但未返回文件信息');
      return result.file;
    }
    if (result.state === 'failed' || result.state === 'expired') {
      throw new Error(result.error || (result.state === 'expired' ? '上传会话已过期' : '服务端处理失败'));
    }
    lastError = result.error || lastError;
    await sleep(1500);
  }
  throw new Error(lastError);
}

/**
 * 大文件：tus 1.0 分片续传。
 * 关键点：Authorization 只在 onBeforeRequest 里设置一次。
 * 若同时传 headers 选项，浏览器会把同名头发两份（重复 Authorization 会被后端判 401）。
 */
export function uploadWithTus(
  file: File,
  onProgress?: (progress: UploadProgress) => void,
): UploadHandle {
  let uploader: TusUpload | null = null;
  let aborted = false;
  let settled = false;
  const hint = kindHint(file);

  const promise = new Promise<FileRef>((resolve, reject) => {
    uploader = new TusUpload(file, {
      endpoint: absoluteApiUrl('/media/uploads'),
      chunkSize: TUS_CHUNK_SIZE,
      retryDelays: [0, 1000, 3000, 5000, 10000, 20000],
      removeFingerprintOnSuccess: true,
      metadata: {
        filename: file.name,
        ...(hint ? { kind_hint: hint } : {}),
      },
      onBeforeRequest: async (request: HttpRequest) => {
        // 大文件上传常超过 access token 的 15 分钟有效期：
        // 这里在每次请求前检查，快过期就先刷新，避免中途 401 导致续传失败。
        let token = tokenStore.getAccessToken();
        const exp = tokenExpiresAt(token);
        if (token && exp > 0 && exp * 1000 - Date.now() < 60_000 && tokenStore.getRefreshToken()) {
          try {
            token = await refreshSession();
          } catch {
            // 刷新失败就继续用旧 token，服务端会给出 401，交由上层提示重新登录
          }
        }
        if (token) request.setHeader('Authorization', `Bearer ${token}`);
      },
      onProgress: (bytesSent, bytesTotal) => {
        onProgress?.({
          phase: 'uploading',
          percent: bytesTotal > 0 ? Math.min(99, Math.floor((bytesSent / bytesTotal) * 100)) : 0,
          bytesSent,
          bytesTotal,
        });
      },
      onSuccess: () => {
        if (aborted || settled) return;
        onProgress?.({ phase: 'finalizing', percent: 99, bytesSent: file.size, bytesTotal: file.size });
        const url = uploader?.url;
        const uploadId = url ? uploadIdFromUrl(url) : '';
        if (!uploadId) {
          settled = true;
          reject(new Error('上传完成但无法解析上传会话 ID'));
          return;
        }
        waitForUploadResult(uploadId).then(
          (ref) => {
            if (aborted || settled) return;
            settled = true;
            resolve(ref);
          },
          (error: unknown) => {
            if (aborted || settled) return;
            settled = true;
            reject(error instanceof Error ? error : new Error('服务端处理失败'));
          },
        );
      },
      onError: (error) => {
        if (aborted || settled) return;
        settled = true;
        reject(new Error(error.message || '分片上传失败'));
      },
    });
    uploader.start();
  });

  return {
    promise,
    abort: () => {
      aborted = true;
      void uploader?.abort(true);
    },
  };
}

/** 文件就绪后创建条目（后端自动补标题/音质/封面）。视频条目会额外带 audio_entry。 */
export async function createEntryFromFile(fileId: string, title?: string): Promise<MediaEntryCreated> {
  const { data } = await api.post<MediaEntryCreated>('/media/entries', {
    file_id: fileId,
    ...(title?.trim() ? { title: title.trim() } : {}),
  });
  return data;
}
