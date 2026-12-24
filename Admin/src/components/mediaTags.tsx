import { AUDIO_MENU_LABELS as QUALITY_LABELS } from '../../../Shared/quality';
import { Space, Tag, Typography } from 'antd';
import type {
  MediaDetectSource,
  MediaEntryStatus,
  MediaKind,
  MediaRelationRole,
  MediaRelationSource,
  MediaVisibility,
  Quality,
} from '../api/types';

export const ENTRY_KIND_LABELS: Record<MediaKind, string> = {
  song: '歌曲',
  mv: 'MV',
};

const ENTRY_KIND_COLORS: Record<MediaKind, string> = {
  song: 'blue',
  mv: 'purple',
};

export { QUALITY_LABELS };

const QUALITY_COLORS: Record<Quality, string> = {
  fluent: 'default',
  standard: 'cyan',
  hq: 'blue',
  lossless: 'green',
  hires: 'gold',
  lossless_ogg: 'green',
  original: 'purple',
};

export const VISIBILITY_LABELS: Record<MediaVisibility, string> = {
  private: '私人',
  shared: '仅用户',
  global: '公开共享',
};

const VISIBILITY_COLORS: Record<MediaVisibility, string> = {
  private: 'default',
  shared: 'orange',
  global: 'green',
};

export const ENTRY_STATUS_LABELS: Record<MediaEntryStatus, string> = {
  processing: '处理中',
  ready: '就绪',
  failed: '失败',
  deleted: '已删除',
};

const ENTRY_STATUS_COLORS: Record<MediaEntryStatus, string> = {
  processing: 'processing',
  ready: 'success',
  failed: 'error',
  deleted: 'default',
};

export const RELATION_ROLE_LABELS: Record<MediaRelationRole, string> = {
  audio: '音频',
  video: '视频',
  lyrics: '歌词',
  video_web: '1080p',
  video_web_720: '720p',
  video_web_low: '480p',
  cover_medium: '中封面',
  cover_large: '大封面',
  cover_small: '小封面',
};

export const RELATION_SOURCE_LABELS: Record<MediaRelationSource, string> = {
  upload: '上传',
  transcoded: '转码',
  extracted: '提取',
  replaced: '替换',
};

export const DETECT_SOURCE_LABELS: Record<MediaDetectSource, string> = {
  tag: '内嵌标签',
  filename: '文件名',
  none: '无（未识别）',
};

export const KIND_FILTER_OPTIONS = (Object.keys(ENTRY_KIND_LABELS) as MediaKind[]).map((kind) => ({
  value: kind,
  label: ENTRY_KIND_LABELS[kind],
}));

export const VISIBILITY_OPTIONS = (Object.keys(VISIBILITY_LABELS) as MediaVisibility[]).map(
  (visibility) => ({
    value: visibility,
    label: VISIBILITY_LABELS[visibility],
  }),
);

export const QUALITY_OPTIONS = (Object.keys(QUALITY_LABELS) as Quality[]).map((quality) => ({
  value: quality,
  label: QUALITY_LABELS[quality],
}));

export function EntryKindTag({ kind }: { kind: MediaKind }) {
  return <Tag color={ENTRY_KIND_COLORS[kind]}>{ENTRY_KIND_LABELS[kind] ?? kind}</Tag>;
}

export function QualityTag({ quality }: { quality: Quality }) {
  return <Tag color={QUALITY_COLORS[quality]}>{QUALITY_LABELS[quality] ?? quality}</Tag>;
}

/** 当前可用音质档位；没有可用音轨时显示占位。 */
export function QualityTags({ qualities }: { qualities: Quality[] | undefined }) {
  const list = Array.isArray(qualities) ? qualities : [];
  if (list.length === 0) {
    return <Typography.Text type="secondary">—</Typography.Text>;
  }
  return (
    <Space size={4} wrap>
      {list.map((quality) => (
        <QualityTag key={quality} quality={quality} />
      ))}
    </Space>
  );
}

export function VisibilityTag({ visibility }: { visibility: MediaVisibility }) {
  return <Tag color={VISIBILITY_COLORS[visibility]}>{VISIBILITY_LABELS[visibility] ?? visibility}</Tag>;
}

export function EntryStatusTag({ status }: { status: MediaEntryStatus }) {
  return (
    <Tag color={ENTRY_STATUS_COLORS[status]}>{ENTRY_STATUS_LABELS[status] ?? status}</Tag>
  );
}
