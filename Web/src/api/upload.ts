import { Upload as TusUpload } from 'tus-js-client';
import { api, absoluteApiUrl, refreshSession } from './client';
import { tokenStore } from '../auth/token';
import type { FileRef, MediaEntryCreated, UploadResponse, UploadResult } from './types';
import { DIRECT_UPLOAD_LIMIT, tusOptions, uploadForm, uploadIdFromUrl, waitForUpload } from '../../../Shared/upload';

export { DIRECT_UPLOAD_LIMIT, kindHint } from '../../../Shared/upload';
/**
 * tus 分片大小。
 *
 * 跨网络（尤其经过反向代理）时，单片越小，单个请求持续的时间越短，
 * 越不容易被链路抖动/中间设备超时切断；4 MB 在「次数」与「开销」之间比较平衡。
 */
export const TUS_CHUNK_SIZE = 4 * 1024 * 1024;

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

export function shouldUseTus(file: File): boolean {
  return file.size > DIRECT_UPLOAD_LIMIT;
}

/** 小文件：一次 multipart POST /api/media/upload。 */
export function uploadDirect(
  file: File,
  onProgress?: (progress: UploadProgress) => void,
): UploadHandle {
  const controller = new AbortController();
  const form = uploadForm(file);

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

/**
 * 大文件：tus 1.0 分片续传。
 * 关键点：Authorization 只在 onBeforeRequest 里设置一次。
 * 若同时传 headers 选项，浏览器会把同名头发两份（重复 Authorization 会被后端判 401）。
 */
export function uploadWithTus(
  file: File,
  onProgress?: (progress: UploadProgress) => void,
): UploadHandle {
  const controller = new AbortController();
  const session = tokenStore.generation();
  let aborted = false;
  let settled = false;
  let current: TusUpload | null = null;
  /** 是否已经重试过一次（网络级失败时换新会话重来） */
  let restarted = false;

  const promise = new Promise<FileRef>((resolve, reject) => {
    controller.signal.addEventListener('abort', () => reject(controller.signal.reason), { once: true });
    const start = () => {
      if (aborted || settled) return;
      if (tokenStore.generation() !== session) {
        settled = true;
        reject(new Error('登录状态已改变，请重新上传'));
        return;
      }
      const uploader = new TusUpload(file, {
        endpoint: absoluteApiUrl('/media/uploads'),
        chunkSize: TUS_CHUNK_SIZE,
        // 网络抖动时多给几次机会：tus 默认重试次数偏少，弱网下很容易直接失败
        retryDelays: [0, 1000, 3000, 5000, 10000, 20000, 30000, 60000],
        // 用 POST + X-HTTP-Method-Override: PATCH 代替 PATCH：
        // 有些反向代理/WAF 会拦 PATCH，服务端两种都支持
        overridePatchMethod: true,
        // 关键：不记录/不使用「断点续传指纹」。
        // tus 恢复上传前会先发 HEAD，而 HEAD 在部分代理/WAF 上会被直接拦掉，
        // 表现为 failed to resume upload（response code: n/a）。
        // 关掉指纹后整个上传只用 POST（有 overridePatchMethod），兼容性最好。
        storeFingerprintForResuming: false,
        ...tusOptions(file, tokenStore, refreshSession, 60),
        onProgress: (bytesSent, bytesTotal) => {
          if (aborted || settled || current !== uploader) return;
          onProgress?.({
            phase: 'uploading',
            percent: bytesTotal > 0 ? Math.min(99, Math.floor((bytesSent / bytesTotal) * 100)) : 0,
            bytesSent,
            bytesTotal,
          });
        },
        onSuccess: () => {
          if (aborted || settled || current !== uploader) return;
          if (tokenStore.generation() !== session) {
            controller.abort();
            return;
          }
          onProgress?.({ phase: 'finalizing', percent: 99, bytesSent: file.size, bytesTotal: file.size });
          const url = uploader.url;
          const uploadId = url ? uploadIdFromUrl(url) : '';
          if (!uploadId) {
            settled = true;
            reject(new Error('上传完成但无法解析上传会话 ID'));
            return;
          }
          waitForUpload<FileRef>(
            async (signal) => (await api.get<UploadResult>(
              `/media/uploads/${encodeURIComponent(uploadId)}/result`, { signal },
            )).data,
            controller.signal,
            { interval: 1500, timeout: 300000 },
          ).then(
            ({ file: ref }) => {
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
          if (aborted || settled || current !== uploader) return;
          const message = error.message || '分片上传失败';
          // 网络级失败（连接被代理/中间设备切断、续传探测失败等）不直接报错：
          // 换一个新上传会话从零重传一次，避免用户被一条 Failed to fetch 卡死。
          const networkish = /resume|HEAD|network|Failed to fetch|ProgressEvent/i.test(message);
          if (networkish && !restarted) {
            restarted = true;
            current = null;
            void uploader.abort().then(
              () => start(),
              () => start(),
            );
            return;
          }
          settled = true;
          reject(new Error(message));
        },
      });
      current = uploader;
      uploader.start();
    };

    start();
  });

  return {
    promise,
    abort: () => {
      if (aborted || settled) return;
      aborted = true;
      controller.abort();
      void current?.abort(true).catch(() => undefined);
    },
  };
}

export type VideoMode = 'both' | 'video' | 'audio';

/** 默认分离成功时，MV 响应额外带 audio_entry。 */
export async function createEntryFromFile(
  fileId: string,
  title?: string,
  videoMode?: VideoMode,
): Promise<MediaEntryCreated> {
  const { data } = await api.post<MediaEntryCreated>('/media/entries', {
    file_id: fileId,
    ...(title?.trim() ? { title: title.trim() } : {}),
    ...(videoMode === 'video' ? { extract_audio: false } : {}),
    ...(videoMode === 'audio' ? { audio_only: true } : {}),
  });
  return data;
}
