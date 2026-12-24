import { useTablePage } from '../hooks/useTablePage';
import { useCallback, useState } from 'react';
import {
  Alert,
  Button,
  Card,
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
import { InboxOutlined, ReloadOutlined } from '@ant-design/icons';
import { SMALL_UPLOAD_LIMIT, listFiles } from '../api/files';
import type { FileRef, StorageKind } from '../api/types';
import { useAuth } from '../auth/useAuth';
import { EntryCreateModal } from '../components/EntryCreateModal';
import { formatBytes, formatDateTime, formatDuration } from '../utils/format';
import { useUploadJob, isActiveStatus } from '../hooks/useUploadJob';
import { KindTag, UploadResultCard } from '../components/UploadResultCard';

const { Dragger } = Upload;

export function UploadPage() {
  const { user } = useAuth();

  const canUpload = user?.role === 'admin' || user?.role === 'user';

  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  // 上传完成后点「创建条目」时带入的文件 ID；与上传任务状态互不影响。
  const [createEntryOpen, setCreateEntryOpen] = useState(false);
  const [createEntryFileId, setCreateEntryFileId] = useState<string | null>(null);
  const readPage = useCallback(() => listFiles(page, pageSize), [page, pageSize]);
  const { items: files, total, loading, refresh: fetchFiles } =
    useTablePage(readPage, '文件列表加载失败', canUpload);
  const { job, autoCreate, setAutoCreate, handlePause, handleResume, handleCancel, handleReset, handleFileSelected, uploadDisabled, displayPercent } = useUploadJob(canUpload, page, setPage, fetchFiles);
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
              onClick={() => void fetchFiles()}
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
