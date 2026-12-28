import { useCallback, useEffect, useRef, useState } from 'react';
import { App } from 'antd';
import { uploadIdFromUrl, waitForUpload } from '../../../Shared/upload';
import axios from 'axios';
import type { Upload as TusUpload } from 'tus-js-client';
import { SMALL_UPLOAD_LIMIT, createTusUpload, getUploadResult, uploadSmall } from '../api/files';
import type { FileRef, Problem, UploadResponse } from '../api/types';
import { refreshSession } from '../api/client';
import { createEntry } from '../api/entries';
import { getErrorMessage } from '../utils/problem';
import { formatBytes } from '../utils/format';
import { useAuth } from '../auth/useAuth';

type UploadMode = 'single' | 'tus';
type UploadPhase = 'uploading' | 'paused' | 'finalizing' | 'success' | 'error';

interface UploadFailure {
  title: string;
  detail?: string;
}

interface UploadJob {
  file: File;
  mode: UploadMode;
  status: UploadPhase;
  uploadedBytes: number;
  totalBytes: number;
  speedBps: number;
  uploadUrl: string | null;
  result: UploadResponse | null;
  error: UploadFailure | null;
}

function makeJob(file: File, mode: UploadMode): UploadJob {
  return {
    file,
    mode,
    status: 'uploading',
    uploadedBytes: 0,
    totalBytes: file.size,
    speedBps: 0,
    uploadUrl: null,
    result: null,
    error: null,
  };
}

export function isActiveStatus(status: UploadPhase): boolean {
  return status === 'uploading' || status === 'paused' || status === 'finalizing';
}

function formatFailureMessage(failure: UploadFailure): string {
  return failure.detail ? `${failure.title}：${failure.detail}` : failure.title;
}

/** 从 problem+json（axios 响应或 tus DetailedError 的响应体）提取 title/detail。 */
function readProblem(value: unknown): UploadFailure | null {
  if (!value || typeof value !== 'object') return null;

  const problem = value as Problem;
  const title = typeof problem.title === 'string' ? problem.title.trim() : '';
  const detailParts: string[] = [];
  const detail = typeof problem.detail === 'string' ? problem.detail.trim() : '';
  if (detail) detailParts.push(detail);

  const firstFieldError = Array.isArray(problem.errors) ? problem.errors[0] : undefined;
  const fieldMessage = firstFieldError?.message?.trim();
  if (fieldMessage) {
    const field = firstFieldError?.field?.trim();
    detailParts.push(field ? `${field}：${fieldMessage}` : fieldMessage);
  }

  const mergedDetail = detailParts.filter((part) => part && part !== title).join('；');
  if (!title && !mergedDetail) return null;

  return { title: title || '上传失败', detail: mergedDetail || undefined };
}

function toUploadFailure(error: unknown, fallback: string): UploadFailure {
  if (axios.isAxiosError(error)) {
    const fromProblem = readProblem(error.response?.data);
    if (fromProblem) return fromProblem;
    return { title: getErrorMessage(error, fallback) };
  }

  if (error instanceof Error) {
    const detailed = error as Error & {
      originalResponse?: { getStatus?: () => number; getBody?: () => string } | null;
    };

    const body = detailed.originalResponse?.getBody?.();
    if (body) {
      try {
        const fromProblem = readProblem(JSON.parse(body));
        if (fromProblem) return fromProblem;
      } catch {
        // 非 JSON 响应，退回状态码提示
      }
    }

    if (detailed.originalResponse) {
      const status = detailed.originalResponse.getStatus?.();
      return { title: status ? `${fallback}（HTTP ${status}）` : fallback };
    }

    return { title: error.message || fallback };
  }

  return { title: fallback };
}

function tusErrorStatus(error: unknown): number | undefined {
  const detailed = error as { originalResponse?: { getStatus?: () => number } } | null;
  return detailed?.originalResponse?.getStatus?.();
}

export function useUploadJob(page: number, setPage: (page: number) => void, fetchFiles: () => Promise<void>) {
  const { message } = App.useApp();
  const { user, refreshUser } = useAuth();
  const [job, setJob] = useState<UploadJob | null>(null);
  // 上传成功后是否自动创建媒资条目（管理端调试用，默认开启）
  const [autoCreate, setAutoCreate] = useState(true);

  const uploadRef = useRef<TusUpload | null>(null);
  // 分片上传遇到 401 时只自动续传一次，避免死循环
  const authRetryRef = useRef(false);
  const cancelControllerRef = useRef<AbortController | null>(null);
  const pollRef = useRef<AbortController | null>(null);
  const sessionRef = useRef(0);
  const pausedRef = useRef(false);
  const canceledRef = useRef(false);

  const speedRef = useRef({ lastTime: 0, lastBytes: 0, speedBps: 0 });
  const pageRef = useRef(page);

  useEffect(() => {
    pageRef.current = page;
  }, [page]);

  const cancelPoll = () => {
    pollRef.current?.abort();
    pollRef.current = null;
  };

  const resetSpeed = (initialBytes: number) => {
    speedRef.current = {
      lastTime: performance.now(),
      lastBytes: initialBytes,
      speedBps: 0,
    };
  };

  /** 指数平滑的速度估算，避免进度条旁的数字剧烈跳动。 */
  const sampleSpeed = (uploadedBytes: number): number => {
    const tracker = speedRef.current;
    const now = performance.now();
    const elapsedSeconds = (now - tracker.lastTime) / 1000;
    if (elapsedSeconds < 0.2) return tracker.speedBps;

    const instant = Math.max(0, uploadedBytes - tracker.lastBytes) / elapsedSeconds;
    tracker.speedBps =
      tracker.speedBps > 0 ? tracker.speedBps * 0.7 + instant * 0.3 : instant;
    tracker.lastTime = now;
    tracker.lastBytes = uploadedBytes;
    return tracker.speedBps;
  };

  // 上传成功后可自动创建条目，建条目失败不影响上传结果。
  const autoCreateEntry = useCallback(
    async (file: FileRef) => {
      // 只有音视频能建条目：歌词/图片上传后不自动建条目
      if (file.kind !== 'audio' && file.kind !== 'video') {
        message.info(
          file.kind === 'lyrics'
            ? '歌词文件已上传，请到「歌词库」登记后指定给歌曲'
            : '该文件不能创建条目（歌词/图片/其它类型）',
        );
        return;
      }
      try {
        const entry = await createEntry({ file_id: file.id });
        message.success(`已自动创建条目：${entry.title}`);
        if (pageRef.current === 1) void fetchFiles();
        else setPage(1);
      } catch (err) {
        message.warning(`文件已上传，但自动建条目失败：${getErrorMessage(err, '未知错误')}`);
      }
    },
    [message, fetchFiles, setPage],
  );

  const refreshAfterUpload = useCallback(() => {
    void refreshUser().catch(() => undefined);
    if (pageRef.current === 1) {
      void fetchFiles();
    } else {
      setPage(1);
    }
  }, [fetchFiles, setPage, refreshUser]);

  // 组件卸载时终止 tus 会话并清理定时器，避免泄漏与后台继续上传。
  useEffect(() => {
    return () => {
      sessionRef.current += 1;
      cancelPoll();
      cancelControllerRef.current?.abort();
      cancelControllerRef.current = null;

      const upload = uploadRef.current;
      uploadRef.current = null;
      if (upload) {
        canceledRef.current = true;
        void upload.abort(true).catch(() => undefined);
      }
    };
  }, []);

  const pollUploadResult = (session: number, uploadId: string) => {
    if (sessionRef.current !== session) return;

    cancelPoll();
    setJob((prev) => (prev ? { ...prev, status: 'finalizing', speedBps: 0 } : prev));

    const controller = new AbortController();
    pollRef.current = controller;
    void waitForUpload<FileRef>(
      (signal) => getUploadResult(uploadId, signal),
      controller.signal,
      {
        interval: 1000, timeout: 120000,
        onReceived: (bytes) => setJob((prev) => prev
          ? { ...prev, uploadedBytes: Math.max(prev.uploadedBytes, bytes) } : prev),
      },
    ).then((data) => {
      if (controller.signal.aborted || sessionRef.current !== session) return;
      const size = data.file.size_bytes;
      setJob((prev) => prev ? { ...prev, result: data, status: 'success', error: null,
        uploadedBytes: size, totalBytes: size, speedBps: 0 } : prev);
      message.success(data.deduplicated ? '上传处理完成（秒传命中）' : '上传处理完成');
      refreshAfterUpload();
      if (autoCreate) void autoCreateEntry(data.file);
    }).catch((err) => {
      if (controller.signal.aborted || sessionRef.current !== session) return;
      const failure = toUploadFailure(err, '上传处理失败');
      setJob((prev) => prev ? { ...prev, status: 'error', error: failure } : prev);
      message.error(formatFailureMessage(failure));
    });
  };

  const startSingleUpload = (file: File) => {
    const session = ++sessionRef.current;
    pausedRef.current = false;
    canceledRef.current = false;
    cancelPoll();
    resetSpeed(0);

    const controller = new AbortController();
    cancelControllerRef.current = controller;
    setJob(makeJob(file, 'single'));

    uploadSmall(
      file,
      (uploadedBytes, totalBytes) => {
        if (sessionRef.current !== session) return;
        const speedBps = sampleSpeed(uploadedBytes);
        setJob((prev) =>
          prev && prev.status === 'uploading' && prev.mode === 'single'
            ? {
                ...prev,
                uploadedBytes,
                totalBytes: totalBytes > 0 ? totalBytes : file.size,
                speedBps,
              }
            : prev,
        );
      },
      controller.signal,
    )
      .then((data) => {
        if (sessionRef.current !== session) return;
        const size = data.file.size_bytes || file.size;
        setJob((prev) =>
          prev
            ? {
                ...prev,
                status: 'success',
                uploadedBytes: size,
                totalBytes: size,
                speedBps: 0,
                result: data,
                error: null,
              }
            : prev,
        );
        message.success(data.deduplicated ? '上传完成（秒传命中）' : '上传完成');
        refreshAfterUpload();
        if (autoCreate) void autoCreateEntry(data.file);
      })
      .catch((err) => {
        if (sessionRef.current !== session || axios.isCancel(err)) return;
        const failure = toUploadFailure(err, '上传失败');
        setJob((prev) => (prev ? { ...prev, status: 'error', speedBps: 0, error: failure } : prev));
        message.error(formatFailureMessage(failure));
      })
      .finally(() => {
        if (cancelControllerRef.current === controller) {
          cancelControllerRef.current = null;
        }
      });
  };

  const startTusUpload = (file: File, uploadUrl: string | null, initialBytes = 0) => {
    const session = ++sessionRef.current;
    pausedRef.current = false;
    canceledRef.current = false;
    cancelPoll();
    resetSpeed(initialBytes);

    setJob((prev) => {
      const base = prev && prev.file === file ? prev : makeJob(file, 'tus');
      return {
        ...base,
        file,
        mode: 'tus',
        status: 'uploading',
        uploadedBytes: Math.max(base.uploadedBytes, initialBytes),
        totalBytes: file.size,
        speedBps: 0,
        uploadUrl: uploadUrl ?? base.uploadUrl,
        result: null,
        error: null,
      };
    });

    let upload: TusUpload;
    upload = createTusUpload(file, {
      uploadUrl,
      onProgress: (uploadedBytes, totalBytes) => {
        if (sessionRef.current !== session) return;
        const speedBps = sampleSpeed(uploadedBytes);
        setJob((prev) =>
          prev && prev.status === 'uploading' && prev.mode === 'tus'
            ? {
                ...prev,
                uploadedBytes,
                totalBytes: totalBytes > 0 ? totalBytes : file.size,
                speedBps,
                uploadUrl: prev.uploadUrl ?? upload.url,
              }
            : prev,
        );
      },
      onUploadUrlAvailable: (url) => {
        if (sessionRef.current !== session) return;
        setJob((prev) => (prev ? { ...prev, uploadUrl: url } : prev));
      },
      onSuccess: () => {
        if (sessionRef.current !== session) return;

        uploadRef.current = null;
        authRetryRef.current = false;
        const finalUrl = upload.url ?? uploadUrl;
        setJob((prev) =>
          prev
            ? {
                ...prev,
                uploadedBytes: file.size,
                totalBytes: file.size,
                speedBps: 0,
                uploadUrl: finalUrl,
              }
            : prev,
        );

        const uploadId = uploadIdFromUrl(finalUrl);
        if (!uploadId) {
          const failure: UploadFailure = {
            title: '上传已完成，但无法解析上传会话 ID',
            detail: '请刷新下方的文件列表确认是否已入库。',
          };
          setJob((prev) => (prev ? { ...prev, status: 'error', error: failure } : prev));
          message.error(formatFailureMessage(failure));
          return;
        }

        pollUploadResult(session, uploadId);
      },
      onError: (error) => {
        if (sessionRef.current !== session) return;
        uploadRef.current = null;
        if (pausedRef.current || canceledRef.current) return;

        // 令牌过期导致的分片 401：刷新后从断点继续，而不是直接判失败。
        if (tusErrorStatus(error) === 401 && !authRetryRef.current) {
          authRetryRef.current = true;
          message.info('登录凭证已刷新，正在从断点续传…');
          const resumeUrl = upload.url ?? uploadUrl;
          refreshSession()
            .then(() => {
              if (sessionRef.current !== session) return;
              startTusUpload(file, resumeUrl);
            })
            .catch(() => {
              if (sessionRef.current !== session) return;
              const failure: UploadFailure = {
                title: '登录状态已失效',
                detail: '自动续传失败，请重新登录后再试',
              };
              setJob((prev) => (prev ? { ...prev, status: 'error', speedBps: 0, error: failure } : prev));
              message.error(formatFailureMessage(failure));
            });
          return;
        }

        const failure = toUploadFailure(error, '分片上传失败');
        setJob((prev) => (prev ? { ...prev, status: 'error', speedBps: 0, error: failure } : prev));
        message.error(formatFailureMessage(failure));
      },
    });

    uploadRef.current = upload;
    upload.start();
  };

  const handleFileSelected = (file: File) => {
    if (job && isActiveStatus(job.status)) {
      message.warning('已有上传任务在进行，请先暂停并取消当前上传');
      return;
    }

    if (file.size === 0) {
      message.error('不能上传空文件');
      return;
    }

    // 上传前按剩余配额预检：可用空间不够就直接拒绝，不再发起上传请求
    const limit = user?.upload_limit_bytes ?? -1;
    if (limit >= 0) {
      const remaining = Math.max(0, limit - (user?.upload_used_bytes ?? 0));
      if (file.size > remaining) {
        message.error(
          `可用配额不足：剩余 ${formatBytes(remaining)}，文件 ${formatBytes(file.size)}`,
        );
        return;
      }
    }

    setJob(null);
    authRetryRef.current = false;

    if (file.size <= SMALL_UPLOAD_LIMIT) {
      startSingleUpload(file);
    } else {
      startTusUpload(file, null);
    }
  };

  const handlePause = () => {
    if (!job || job.mode !== 'tus' || job.status !== 'uploading') return;

    const upload = uploadRef.current;
    if (!upload) return;

    pausedRef.current = true;
    // 保留实例：取消时仍可调用 abort(true) 终止服务端会话；继续时会创建新实例。
    void upload.abort(false).catch(() => undefined);

    setJob((prev) =>
      prev
        ? {
            ...prev,
            status: 'paused',
            speedBps: 0,
            uploadUrl: prev.uploadUrl ?? upload.url,
          }
        : prev,
    );
    message.info('已暂停上传，可点击「继续」从断点续传');
  };

  const handleResume = () => {
    if (!job || job.mode !== 'tus' || job.status !== 'paused') return;
    if (!job.uploadUrl) {
      message.warning('未找到上次的上传地址，将重新开始上传');
    }
    startTusUpload(job.file, job.uploadUrl, job.uploadedBytes);
    message.info('继续上传');
  };

  const handleReset = () => {
    sessionRef.current += 1;
    cancelPoll();
    pausedRef.current = false;
    canceledRef.current = false;

    cancelControllerRef.current?.abort();
    cancelControllerRef.current = null;

    const upload = uploadRef.current;
    uploadRef.current = null;
    if (upload) {
      void upload.abort(true).catch(() => undefined);
    }

    setJob(null);
  };

  const handleCancel = () => {
    if (!job) return;
    handleReset();
    message.info('已取消上传');
  };

  const uploadDisabled = job !== null && isActiveStatus(job.status);
  const percent = job
    ? Math.min(
        100,
        Math.max(
          0,
          job.totalBytes > 0 ? Math.round((job.uploadedBytes / job.totalBytes) * 100) : 0,
        ),
      )
    : 0;
  const displayPercent = job?.status === 'finalizing' ? 100 : percent;

  return { job, autoCreate, setAutoCreate, handlePause, handleResume, handleCancel, handleReset, handleFileSelected, uploadDisabled, displayPercent };
}
