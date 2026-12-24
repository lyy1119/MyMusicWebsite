// 两个应用分别持有凭据、Axios 客户端和 tus 实例，共享线上的协议与状态判断。
export const DIRECT_UPLOAD_LIMIT = 32 * 1024 * 1024;

export function kindHint(file: Pick<File, 'type' | 'name'>) {
  const mime = file.type.toLowerCase();
  if (mime.startsWith('audio/')) return 'audio';
  if (mime.startsWith('video/')) return 'video';
  if (mime.startsWith('image/')) return 'image';
  const ext = file.name.split('.').pop()?.toLowerCase() ?? '';
  if (['mp3', 'flac', 'm4a', 'aac', 'wav', 'ogg', 'opus', 'wma', 'aiff', 'ape'].includes(ext)) return 'audio';
  if (['mp4', 'mkv', 'webm', 'mov', 'avi', 'flv', 'm4v', 'ts'].includes(ext)) return 'video';
  if (mime === 'application/lrc' || ext === 'lrc' || ext === 'txt') return 'lyrics';
  return undefined;
}

export function uploadForm(file: File) {
  const form = new FormData();
  form.append('file', file, file.name);
  const kind = kindHint(file);
  if (kind) form.append('kind_hint', kind);
  return form;
}

export function tokenExpiresAt(token: string | null): number {
  const parts = token?.split('.');
  if (!parts || parts.length !== 3) return 0;
  try {
    const raw = parts[1].replace(/-/g, '+').replace(/_/g, '/');
    const payload = JSON.parse(atob(raw.padEnd(Math.ceil(raw.length / 4) * 4, '=')));
    return typeof payload.exp === 'number' ? payload.exp : 0;
  } catch {
    return 0;
  }
}

interface Session {
  getAccessToken(): string | null;
  getRefreshToken(): string | null;
}

export function tusOptions(file: File, session: Session, refresh: () => Promise<string>, skewSeconds: number) {
  const metadata: Record<string, string> = { filename: file.name };
  const kind = kindHint(file);
  if (kind) metadata.kind_hint = kind;
  return {
    metadata,
    removeFingerprintOnSuccess: true,
    // 只在这里写一次 Authorization，避免 XHR 合并两个同名请求头。
    async onBeforeRequest(request: { setHeader(name: string, value: string): void }) {
      let token = session.getAccessToken();
      const exp = tokenExpiresAt(token);
      if (token && exp > 0 && exp * 1000 <= Date.now() + skewSeconds * 1000 && session.getRefreshToken()) {
        try {
          token = await refresh();
        } catch {
          token = session.getAccessToken();
        }
      }
      if (token) request.setHeader('Authorization', `Bearer ${token}`);
    },
  };
}

export function uploadIdFromUrl(url: string | null): string {
  if (!url) return '';
  try {
    const path = new URL(url, 'https://upload.invalid/').pathname;
    return decodeURIComponent(path.split('/').filter(Boolean).pop() ?? '');
  } catch {
    return '';
  }
}

interface Result<T> {
  state: string;
  file?: T;
  error?: string | null;
  deduplicated?: boolean;
  received_bytes?: number;
}

function sleep(ms: number, signal: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', cancel);
      resolve();
    }, ms);
    function cancel() {
      clearTimeout(timer);
      reject(signal.reason);
    }
    signal.addEventListener('abort', cancel, { once: true });
  });
}

export async function waitForUpload<T>(
  read: (signal: AbortSignal) => Promise<Result<T>>,
  signal: AbortSignal,
  options: { interval: number; timeout: number; onReceived?: (bytes: number) => void },
) {
  const deadline = Date.now() + options.timeout;
  while (Date.now() < deadline) {
    signal.throwIfAborted();
    let result: Result<T> | undefined;
    try {
      result = await read(signal);
    } catch (err) {
      signal.throwIfAborted();
      // 收尾结果可能暂未登记。鉴权和参数错误直接交给调用方处理。
      const status = (err as { response?: { status?: number } })?.response?.status;
      if (status && status < 500 && status !== 404 && status !== 429) throw err;
    }
    signal.throwIfAborted();
    if (result?.state === 'completed') {
      if (!result.file) throw new Error('上传完成但未返回文件信息');
      return { file: result.file, deduplicated: Boolean(result.deduplicated) };
    }
    if (result?.state === 'failed' || result?.state === 'expired') {
      throw new Error(result.error || (result.state === 'expired' ? '上传会话已过期' : '服务端处理失败'));
    }
    if (typeof result?.received_bytes === 'number') options.onReceived?.(result.received_bytes);
    await sleep(options.interval, signal);
  }
  throw new Error('服务端处理超时，请稍后刷新文件列表确认');
}
