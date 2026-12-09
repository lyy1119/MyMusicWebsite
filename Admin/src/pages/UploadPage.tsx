import { useCallback, useEffect, useRef, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Descriptions,
  Empty,
  Flex,
  Progress,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
  Upload,
  type TableProps,
} from 'antd';
import { CloudUploadOutlined, CopyOutlined, InboxOutlined, ReloadOutlined } from '@ant-design/icons';
import axios from 'axios';
import type { Upload as TusUpload } from 'tus-js-client';
import {
  SMALL_UPLOAD_LIMIT,
  createTusUpload,
  getUploadResult,
  listFiles,
  uploadSmall,
} from '../api/files';
import type { FileRef, Problem, StorageKind, UploadResponse } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { refreshSession } from '../api/client';
import { createEntry } from '../api/entries';
import { EntryCreateModal } from '../components/EntryCreateModal';
import { formatBytes, formatDateTime, formatDuration } from '../utils/format';
import { getErrorMessage } from '../utils/problem';

const { Dragger } = Upload;

const KIND_LABELS: Record<StorageKind, string> = {
  audio: '音频',
  video: '视频',
  image: '图片',
  lyrics: '歌词',
  other: '其他',
};

const KIND_COLORS: Record<StorageKind, string> = {
  audio: 'blue',
  video: 'purple',
  image: 'green',
  lyrics: 'orange',
  other: 'default',
};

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

function isActiveStatus(status: UploadPhase): boolean {
  return status === 'uploading' || status === 'paused' || status === 'finalizing';
}

function KindTag({ kind }: { kind: StorageKind }) {
  return <Tag color={KIND_COLORS[kind]}>{KIND_LABELS[kind] ?? kind}</Tag>;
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

function extractUploadId(url: string | null): string | null {
  if (!url) return null;
  const path = url.split('?')[0].split('#')[0].replace(/\/+$/, '');
  const segment = path.slice(path.lastIndexOf('/') + 1);
  if (!segment) return null;
  try {
    return decodeURIComponent(segment);
  } catch {
    return segment;
  }
}

async function copyText(text: string): Promise<void> {
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text);
    return;
  }

  const textarea = document.createElement('textarea');
  textarea.value = text;
  textarea.style.position = 'fixed';
  textarea.style.opacity = '0';
  document.body.appendChild(textarea);
  textarea.select();
  const copied = document.execCommand('copy');
  document.body.removeChild(textarea);
  if (!copied) throw new Error('copy failed');
}

function UploadResultCard({
  result,
  onReset,
  onCreateEntry,
}: {
  result: UploadResponse;
  onReset: () => void;
  onCreateEntry: (file: FileRef) => void;
}) {
  const { message } = App.useApp();
  const file = result.file;

  const handleCopy = async () => {
    try {
      await copyText(file.id);
      message.success('已复制文件 ID');
    } catch {
      message.error('复制失败，请手动选择文件 ID 复制');
    }
  };

  return (
    <Card
      title={
        <Space size={8}>
          <CloudUploadOutlined style={{ color: '#52c41a' }} />
          上传完成
        </Space>
      }
      extra={
        <Space>
          <Button type="primary" onClick={() => onCreateEntry(file)}>
            创建条目
          </Button>
          <Button onClick={onReset}>上传其他文件</Button>
        </Space>
      }
    >
      <Descriptions column={{ xs: 1, sm: 1, md: 2 }} size="middle">
        <Descriptions.Item label="去重结果">
          <Tag color={result.deduplicated ? 'gold' : 'green'}>
            {result.deduplicated ? '秒传命中' : '新文件'}
          </Tag>
        </Descriptions.Item>
        <Descriptions.Item label="类型">
          <KindTag kind={file.kind} />
        </Descriptions.Item>
        <Descriptions.Item label="大小">{formatBytes(file.size_bytes)}</Descriptions.Item>
        <Descriptions.Item label="sha256（前 12 位）">
          <Typography.Text className="mono">{file.sha256.slice(0, 12)}</Typography.Text>
        </Descriptions.Item>
        <Descriptions.Item label="文件 ID" span={2}>
          <Space wrap size={8}>
            <Typography.Text className="mono">{file.id}</Typography.Text>
            <Button size="small" icon={<CopyOutlined />} onClick={() => void handleCopy()}>
              复制文件 ID
            </Button>
          </Space>
        </Descriptions.Item>
      </Descriptions>
    </Card>
  );
}

export function UploadPage() {
  const { message } = App.useApp();
  const { user } = useAuth();

  const canUpload = user?.role === 'admin' || user?.role === 'user';

  const [files, setFiles] = useState<FileRef[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [job, setJob] = useState<UploadJob | null>(null);
  // 上传完成后点「创建条目」时带入的文件 ID；与上传任务状态互不影响。
  const [createEntryOpen, setCreateEntryOpen] = useState(false);
  const [createEntryFileId, setCreateEntryFileId] = useState<string | null>(null);
  // 上传成功后是否自动创建媒资条目（管理端调试用，默认开启）
  const [autoCreate, setAutoCreate] = useState(true);

  const uploadRef = useRef<TusUpload | null>(null);
  // 分片上传遇到 401 时只自动续传一次，避免死循环
  const authRetryRef = useRef(false);
  const cancelControllerRef = useRef<AbortController | null>(null);
  const pollTimerRef = useRef<number | null>(null);
  const sessionRef = useRef(0);
  const pausedRef = useRef(false);
  const canceledRef = useRef(false);

  const speedRef = useRef({ lastTime: 0, lastBytes: 0, speedBps: 0 });
  const pageRef = useRef(page);
  const pageSizeRef = useRef(pageSize);

  useEffect(() => {
    pageRef.current = page;
    pageSizeRef.current = pageSize;
  }, [page, pageSize]);

  const clearPollTimer = () => {
    if (pollTimerRef.current !== null) {
      window.clearTimeout(pollTimerRef.current);
      pollTimerRef.current = null;
    }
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

  const fetchFiles = useCallback(
    async (targetPage: number, targetPageSize: number) => {
      setLoading(true);
      try {
        const data = await listFiles(targetPage, targetPageSize);
        setFiles(Array.isArray(data.items) ? data.items : []);
        setTotal(typeof data.total === 'number' ? data.total : 0);
      } catch (err) {
        setFiles([]);
        setTotal(0);
        message.error(getErrorMessage(err, '文件列表加载失败'));
      } finally {
        setLoading(false);
      }
    },
    [message],
  );

  useEffect(() => {
    if (!canUpload) {
      setFiles([]);
      setTotal(0);
      setLoading(false);
      return;
    }
    void fetchFiles(page, pageSize);
  }, [canUpload, fetchFiles, page, pageSize]);

  // autoCreateEntry 在上传成功后自动建条目；失败只提示，不影响上传结果。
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
        void fetchFiles(1, pageSizeRef.current);
        setPage(1);
      } catch (err) {
        message.warning(`文件已上传，但自动建条目失败：${getErrorMessage(err, '未知错误')}`);
      }
    },
    [message, fetchFiles],
  );

  const refreshAfterUpload = useCallback(() => {
    if (pageRef.current === 1) {
      void fetchFiles(1, pageSizeRef.current);
    } else {
      setPage(1);
    }
  }, [fetchFiles]);

  // 组件卸载时终止 tus 会话并清理定时器，避免泄漏与后台继续上传。
  useEffect(() => {
    return () => {
      sessionRef.current += 1;
      if (pollTimerRef.current !== null) {
        window.clearTimeout(pollTimerRef.current);
        pollTimerRef.current = null;
      }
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

    clearPollTimer();
    setJob((prev) => (prev ? { ...prev, status: 'finalizing', speedBps: 0 } : prev));

    const run = async (attempt: number) => {
      if (sessionRef.current !== session) return;

      try {
        const result = await getUploadResult(uploadId);
        if (sessionRef.current !== session) return;

        if (result.state === 'completed') {
          const completedFile = result.file;
          if (!completedFile) {
            const failure: UploadFailure = {
              title: '处理完成但未返回文件信息',
              detail: '请稍后刷新文件列表确认是否已入库。',
            };
            setJob((prev) => (prev ? { ...prev, status: 'error', error: failure } : prev));
            message.error(formatFailureMessage(failure));
            return;
          }

          const data: UploadResponse = {
            file: completedFile,
            deduplicated: Boolean(result.deduplicated),
          };
          setJob((prev) =>
            prev
              ? {
                  ...prev,
                  status: 'success',
                  result: data,
                  error: null,
                  uploadedBytes: completedFile.size_bytes,
                  totalBytes: completedFile.size_bytes,
                  speedBps: 0,
                }
              : prev,
          );
          message.success(data.deduplicated ? '上传处理完成（秒传命中）' : '上传处理完成');
          refreshAfterUpload();
          if (autoCreate) void autoCreateEntry(data.file);
          return;
        }

        if (result.state === 'failed' || result.state === 'expired') {
          const failure: UploadFailure = {
            title: result.state === 'expired' ? '上传会话已过期' : '上传处理失败',
            detail:
              result.error ||
              (result.state === 'expired'
                ? '请重新选择文件上传。'
                : '服务端处理失败，请稍后重试。'),
          };
          setJob((prev) => (prev ? { ...prev, status: 'error', error: failure } : prev));
          message.error(formatFailureMessage(failure));
          return;
        }

        if (typeof result.received_bytes === 'number') {
          setJob((prev) =>
            prev
              ? { ...prev, uploadedBytes: Math.max(prev.uploadedBytes, result.received_bytes ?? 0) }
              : prev,
          );
        }

        if (attempt >= 120) {
          const failure: UploadFailure = {
            title: '上传处理超时',
            detail: '文件可能仍在服务端处理中，请稍后刷新文件列表确认。',
          };
          setJob((prev) => (prev ? { ...prev, status: 'error', error: failure } : prev));
          message.error(formatFailureMessage(failure));
          return;
        }

        pollTimerRef.current = window.setTimeout(() => {
          void run(attempt + 1);
        }, 1000);
      } catch (err) {
        if (sessionRef.current !== session) return;

        // 收尾结果可能尚未写入，404 或短暂网络错误时稍作重试。
        const status = axios.isAxiosError(err) ? err.response?.status : undefined;
        if (attempt < 3 && (status === 404 || status === undefined)) {
          pollTimerRef.current = window.setTimeout(() => {
            void run(attempt + 1);
          }, 1000);
          return;
        }

        const failure = toUploadFailure(err, '查询上传结果失败');
        setJob((prev) => (prev ? { ...prev, status: 'error', speedBps: 0, error: failure } : prev));
        message.error(formatFailureMessage(failure));
      }
    };

    void run(0);
  };

  const startSingleUpload = (file: File) => {
    const session = ++sessionRef.current;
    pausedRef.current = false;
    canceledRef.current = false;
    clearPollTimer();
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
    clearPollTimer();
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

        const uploadId = extractUploadId(finalUrl);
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
    if (!canUpload) {
      message.error('听众角色不支持上传');
      return;
    }

    if (job && isActiveStatus(job.status)) {
      message.warning('已有上传任务在进行，请先暂停并取消当前上传');
      return;
    }

    if (file.size === 0) {
      message.error('不能上传空文件');
      return;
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

  const handleCancel = () => {
    if (!job) return;

    sessionRef.current += 1;
    clearPollTimer();
    canceledRef.current = true;
    pausedRef.current = false;

    cancelControllerRef.current?.abort();
    cancelControllerRef.current = null;

    const upload = uploadRef.current;
    uploadRef.current = null;
    if (upload) {
      void upload.abort(true).catch(() => undefined);
    }

    setJob(null);
    message.info('已取消上传');
  };

  const handleReset = () => {
    sessionRef.current += 1;
    clearPollTimer();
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

  const uploadDisabled = !canUpload || (job !== null && isActiveStatus(job.status));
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

  const columns: TableProps<FileRef>['columns'] = [
    {
      title: '文件名',
      dataIndex: 'original_name',
      key: 'original_name',
      width: 260,
      ellipsis: true,
      render: (value: string | null, record) =>
        value ? (
          value
        ) : (
          <Typography.Text type="secondary">未命名（{record.id.slice(0, 8)}）</Typography.Text>
        ),
    },
    {
      title: '类型',
      dataIndex: 'kind',
      key: 'kind',
      width: 100,
      render: (value: StorageKind) => <KindTag kind={value} />,
    },
    {
      title: '大小',
      dataIndex: 'size_bytes',
      key: 'size_bytes',
      width: 110,
      render: (value: number) => formatBytes(value),
    },
    {
      title: '时长',
      dataIndex: 'duration_ms',
      key: 'duration_ms',
      width: 100,
      render: (value: number | null) => (
        <Typography.Text type={value === null ? 'secondary' : undefined}>
          {formatDuration(value)}
        </Typography.Text>
      ),
    },
    {
      title: 'sha256',
      dataIndex: 'sha256',
      key: 'sha256',
      width: 120,
      render: (value: string) => <Typography.Text className="mono">{value.slice(0, 8)}</Typography.Text>,
    },
    {
      title: '引用数',
      dataIndex: 'ref_count',
      key: 'ref_count',
      width: 90,
      render: (value: number) => value ?? 0,
    },
    {
      title: '上传时间',
      dataIndex: 'created_at',
      key: 'created_at',
      width: 160,
      render: (value: number) => formatDateTime(value),
    },
  ];

  return (
    <div className="page-stack">
      {!canUpload && (
        <Alert
          type="warning"
          showIcon
          message="听众角色不支持上传"
          description="当前账号为听众（audience）角色，只能浏览已有内容；如需上传文件，请联系管理员调整角色。"
        />
      )}

      <Card
        title="上传文件"
        extra={
          <Space size={8}>
            <span style={{ color: '#8c8c8c' }}>上传后自动创建条目</span>
            <Switch checked={autoCreate} onChange={setAutoCreate} disabled={!canUpload} />
          </Space>
        }
      >
        <Dragger
          className="upload-dragger"
          multiple={false}
          showUploadList={false}
          disabled={uploadDisabled}
          beforeUpload={(file) => {
            handleFileSelected(file);
            return Upload.LIST_IGNORE;
          }}
        >
          <p className="ant-upload-drag-icon">
            <InboxOutlined />
          </p>
          <p className="ant-upload-text">
            {canUpload ? '点击或拖拽文件到此区域上传' : '当前角色不可上传'}
          </p>
          <p className="ant-upload-hint">
            单文件不超过 {formatBytes(SMALL_UPLOAD_LIMIT)} 时走单次上传，超过时自动切换为 8 MB
            分片断点续传；一次仅支持一个文件。上传成功后会自动创建媒资条目，也可关闭开关手动创建。
          </p>
        </Dragger>
      </Card>

      {job && job.status === 'success' && job.result && (
        <UploadResultCard
          result={job.result}
          onReset={handleReset}
          onCreateEntry={(file) => {
            setCreateEntryFileId(file.id);
            setCreateEntryOpen(true);
          }}
        />
      )}

      {job && isActiveStatus(job.status) && (
        <Card
          title="上传进度"
          extra={
            <Tag
              color={
                job.status === 'paused' ? 'gold' : job.status === 'finalizing' ? 'processing' : 'blue'
              }
            >
              {job.status === 'paused'
                ? '已暂停'
                : job.status === 'finalizing'
                  ? '服务端处理中'
                  : '上传中'}
            </Tag>
          }
        >
          <Flex vertical gap={14}>
            <Space direction="vertical" size={2} className="upload-file-name">
              <Typography.Text strong ellipsis>
                {job.file.name}
              </Typography.Text>
              <Typography.Text type="secondary">
                {formatBytes(job.totalBytes)} · {job.mode === 'tus' ? '分片上传' : '单次上传'}
              </Typography.Text>
            </Space>

            <Progress
              percent={displayPercent}
              status={job.status === 'paused' ? 'normal' : 'active'}
              strokeColor={job.status === 'paused' ? '#faad14' : undefined}
            />

            <Flex justify="space-between" wrap="wrap" gap={8}>
              <Typography.Text type="secondary">
                已传 {formatBytes(job.uploadedBytes)} / {formatBytes(job.totalBytes)}
              </Typography.Text>
              <Space size={16}>
                <Typography.Text type="secondary">
                  {job.status === 'uploading' ? `${formatBytes(job.speedBps)}/s` : '—'}
                </Typography.Text>
                <Typography.Text strong>{displayPercent}%</Typography.Text>
              </Space>
            </Flex>

            <Space wrap>
              {job.mode === 'tus' && job.status === 'uploading' && (
                <Button onClick={handlePause}>暂停</Button>
              )}
              {job.mode === 'tus' && job.status === 'paused' && (
                <Button type="primary" onClick={handleResume}>
                  继续
                </Button>
              )}
              {(job.status === 'uploading' || job.status === 'paused') && (
                <Button danger onClick={handleCancel}>
                  取消
                </Button>
              )}
              {job.status === 'finalizing' && (
                <Typography.Text type="secondary">
                  传输已完成，正在等待服务端哈希、探测与去重…
                </Typography.Text>
              )}
            </Space>
          </Flex>
        </Card>
      )}

      {job && job.status === 'error' && job.error && (
        <Alert
          type="error"
          showIcon
          message={job.error.title}
          description={job.error.detail}
          action={
            <Button size="small" onClick={handleReset}>
              重新上传
            </Button>
          }
        />
      )}

      <Card
        title="我上传过的文件"
        extra={
          <Space>
            <Typography.Text type="secondary">共 {total} 个文件</Typography.Text>
            <Button
              icon={<ReloadOutlined />}
              loading={loading}
              disabled={!canUpload}
              onClick={() => void fetchFiles(page, pageSize)}
            >
              刷新
            </Button>
          </Space>
        }
      >
        <Table<FileRef>
          rowKey="id"
          columns={columns}
          dataSource={files}
          loading={loading}
          scroll={{ x: 1000 }}
          locale={{
            emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="还没有上传过文件" />,
          }}
          pagination={{
            current: page,
            pageSize,
            total,
            showSizeChanger: true,
            pageSizeOptions: [10, 20, 50, 100],
            showTotal: (count, range) => `第 ${range[0]}-${range[1]} 条 / 共 ${count} 条`,
            onChange: (nextPage, nextPageSize) => {
              if (nextPageSize !== pageSize) {
                setPageSize(nextPageSize);
                setPage(1);
              } else {
                setPage(nextPage);
              }
            },
          }}
        />
      </Card>

      <EntryCreateModal
        open={createEntryOpen}
        initialFileId={createEntryFileId}
        onCancel={() => setCreateEntryOpen(false)}
        onCreated={() => setCreateEntryOpen(false)}
      />
    </div>
  );
}
