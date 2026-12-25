// Web 与管理台各自注入带认证的客户端。单条和批量仍使用各自的权限入口。
export interface TranscodeResult {
  queued: number;
  entries?: number;
}

interface Client {
  post<T>(url: string, body?: { ids: string[] }, config?: { params: { force: number } }): Promise<{ data: T }>;
}

type TranscodeRequest =
  | { scope: 'entry'; id: string }
  | { scope: 'admin'; force: boolean; ids?: string[] };

export async function requestTranscode(client: Client, request: TranscodeRequest): Promise<TranscodeResult> {
  if (request.scope === 'entry') {
    const path = `/media/entries/${encodeURIComponent(request.id)}/transcode`;
    return (await client.post<TranscodeResult>(path)).data;
  }
  const { force, ids } = request;
  if (force && !ids?.length) throw new Error('请选择要强制重转的条目');
  const { data } = await client.post<TranscodeResult>(
    '/admin/maintenance/transcode',
    ids?.length ? { ids } : undefined,
    force ? { params: { force: 1 } } : undefined,
  );
  return data;
}

// 仅展示数据库中的关联状态。旧服务端未返回映射时不推断清单缺失。
export function manifestLabel(
  hls: Record<string, string> | undefined, kind: 'audio' | 'video', quality: string,
): string {
  if (!hls || quality === 'original') return '';
  return hls[`${kind}:${quality}`] ? 'M3U8 已关联' : 'M3U8 未关联';
}
