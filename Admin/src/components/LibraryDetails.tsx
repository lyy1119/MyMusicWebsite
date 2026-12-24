import {
  Button,
  Descriptions,
  Drawer,
  Empty,
  Flex,
  Space,
  Spin,
  Table,
  Tag,
  Typography,
  type TableProps,
} from 'antd';
import { CustomerServiceOutlined, PictureOutlined, SyncOutlined } from '@ant-design/icons';
import type { MediaEntry, MediaRelation } from '../api/types';
import {
  RELATION_ROLE_LABELS,
  RELATION_SOURCE_LABELS,
  EntryKindTag,
  EntryStatusTag,
  QualityTag,
  QualityTags,
  VisibilityTag,
} from '../components/mediaTags';
import { useCoverUrl } from '../hooks/useCoverUrl';
import { formatBytes, formatDateTime, formatDuration } from '../utils/format';

/** 带 Authorization 的封面缩略图（axios → blob → objectURL），无封面时显示占位图标。 */
export function CoverThumb({
  entryId,
  coverPath,
  size = 'small',
  dimension = 64,
}: {
  entryId: string;
  coverPath: string | null;
  size?: 'large' | 'small';
  dimension?: number;
}) {
  const url = useCoverUrl(entryId, coverPath, size);
  const style = { width: dimension, height: dimension };

  if (!url) {
    return (
      <div className="cover-thumb cover-thumb-empty" style={style}>
        <CustomerServiceOutlined />
      </div>
    );
  }

  return <img className="cover-thumb" style={style} src={url} alt="封面" />;
}

interface Props {
  detail: MediaEntry | null;
  detailId: string | null;
  detailLoading: boolean;
  closeDetail: () => void;
  extractingCover: boolean;
  extractingMeta: boolean;
  handleExtractCover: () => void;
  handleExtractMeta: () => void;
  openEditFromDetail: () => void;
}

export function LibraryDetails({ detail, detailId, detailLoading, closeDetail, extractingCover, extractingMeta, handleExtractCover, handleExtractMeta, openEditFromDetail }: Props) {
  const relationColumns: TableProps<MediaRelation>['columns'] = [
    {
      title: '角色',
      dataIndex: 'role',
      key: 'role',
      width: 130,
      render: (_, record) => (
        <Space size={4} wrap>
          <Tag>{RELATION_ROLE_LABELS[record.role] ?? record.role}</Tag>
          {record.is_primary && <Tag color="gold">主轨</Tag>}
        </Space>
      ),
    },
    {
      title: '音质',
      dataIndex: 'quality',
      key: 'quality',
      width: 90,
      render: (value: MediaRelation['quality']) =>
        value ? (
          <QualityTag quality={value} />
        ) : (
          <Typography.Text type="secondary">—</Typography.Text>
        ),
    },
    {
      title: '大小',
      key: 'size',
      width: 100,
      render: (_, record) => formatBytes(record.file.size_bytes),
    },
    {
      title: 'codec',
      dataIndex: ['file', 'codec'],
      key: 'codec',
      width: 100,
      render: (value: string | null) => value ?? '—',
    },
    {
      title: 'bitrate',
      dataIndex: ['file', 'bitrate_kbps'],
      key: 'bitrate',
      width: 110,
      render: (value: number | null) => (value ? `${value} kbps` : '—'),
    },
    {
      title: '时长',
      key: 'duration',
      width: 90,
      render: (_, record) => formatDuration(record.file.duration_ms),
    },
    {
      title: '来源',
      dataIndex: 'source',
      key: 'source',
      width: 90,
      render: (value: MediaRelation['source']) => (
        <Typography.Text type="secondary">
          {RELATION_SOURCE_LABELS[value] ?? value}
        </Typography.Text>
      ),
    },
  ];

  return (
    <Drawer
      title={detail ? `条目详情：${detail.title}` : '条目详情'}
      width={760}
      open={detailId !== null}
      onClose={closeDetail}
      extra={
        detail ? (
          <Space wrap>
            <Button
              icon={<PictureOutlined />}
              loading={extractingCover}
              onClick={() => void handleExtractCover()}
            >
              提取封面
            </Button>
            <Button
              icon={<SyncOutlined />}
              loading={extractingMeta}
              onClick={() => void handleExtractMeta()}
            >
              提取 meta
            </Button>
            <Button onClick={openEditFromDetail}>编辑</Button>
          </Space>
        ) : null
      }
    >
      {detailLoading || !detail ? (
        <Flex justify="center" style={{ padding: '48px 0' }}>
          <Spin />
        </Flex>
      ) : (
        <>
          <Flex gap={20} wrap="wrap" align="flex-start" style={{ marginBottom: 20 }}>
            <CoverThumb
              entryId={detail.id}
              coverPath={detail.cover_url}
              size="large"
              dimension={128}
            />
            <Space direction="vertical" size={6}>
              <Typography.Title level={4} style={{ margin: 0 }}>
                {detail.title}
              </Typography.Title>
              <Space wrap size={6}>
                <EntryKindTag kind={detail.kind} />
                <EntryStatusTag status={detail.status} />
                <VisibilityTag visibility={detail.visibility} />
                {detail.has_mv && <Tag color="geekblue">含 MV</Tag>}
              </Space>
              <Typography.Text type="secondary">
                {[detail.artist, detail.album].filter(Boolean).join(' · ') || '未知艺术家'}
              </Typography.Text>
            </Space>
          </Flex>
          <Descriptions size="small" bordered column={2}>
            <Descriptions.Item label="艺术家">{detail.artist ?? '—'}</Descriptions.Item>
            <Descriptions.Item label="专辑">{detail.album ?? '—'}</Descriptions.Item>
            <Descriptions.Item label="流派">{detail.genre ?? '—'}</Descriptions.Item>
            <Descriptions.Item label="发行年份">{detail.release_year ?? '—'}</Descriptions.Item>
            <Descriptions.Item label="音轨号">{detail.track_no ?? '—'}</Descriptions.Item>
            <Descriptions.Item label="声音平衡增益">
              {typeof detail.gain === 'number' ? `${detail.gain} ×` : '—'}
            </Descriptions.Item>
            <Descriptions.Item label="时长">{formatDuration(detail.duration_ms)}</Descriptions.Item>
            <Descriptions.Item label="可用音质">
              <QualityTags qualities={detail.qualities} />
            </Descriptions.Item>
            <Descriptions.Item label="播放次数">{detail.play_count ?? 0}</Descriptions.Item>
            <Descriptions.Item label="所有者">
              <Typography.Text className="mono">{detail.owner_id}</Typography.Text>
            </Descriptions.Item>
            <Descriptions.Item label="条目 ID">
              <Typography.Text className="mono">{detail.id}</Typography.Text>
            </Descriptions.Item>
            <Descriptions.Item label="创建时间">
              {formatDateTime(detail.created_at)}
            </Descriptions.Item>
            <Descriptions.Item label="更新时间">
              {formatDateTime(detail.updated_at)}
            </Descriptions.Item>
            <Descriptions.Item label="简介" span={2}>
              {detail.description || '—'}
            </Descriptions.Item>
            <Descriptions.Item label="管理备注" span={2}>
              {detail.admin_note || '—'}
            </Descriptions.Item>
          </Descriptions>
          <Typography.Title level={5} style={{ marginTop: 24 }}>
            关联文件（{detail.relations.length}）
          </Typography.Title>
          <Table<MediaRelation>
            rowKey="id"
            size="small"
            columns={relationColumns}
            dataSource={detail.relations}
            pagination={false}
            scroll={{ x: 760 }}
            locale={{
              emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无关联文件" />,
            }}
          />
        </>
      )}
    </Drawer>
  );
}
