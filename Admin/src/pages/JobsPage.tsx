import { useCallback, useEffect, useState } from 'react';
import {
  App,
  Button,
  Card,
  Checkbox,
  Empty,
  Flex,
  Popconfirm,
  Progress,
  Select,
  Space,
  Table,
  Tag,
  Tooltip,
  Typography,
  type TableProps,
} from 'antd';
import { ClearOutlined, DeleteOutlined, ReloadOutlined } from '@ant-design/icons';
import { clearAllJobs, clearFinishedJobs, deleteJobs, listJobs } from '../api/admin';
import type { Job, JobStatus, JobType } from '../api/types';
import { formatBytes, formatDateTime } from '../utils/format';
import { getErrorMessage } from '../utils/problem';

const JOB_TYPE_LABELS: Record<JobType, string> = {
  probe: '探测',
  transcode: '转码',
  extract_audio: '提取音频',
  extract_cover: '提取封面',
  extract_lyrics: '提取歌词',
  gc_file: '文件回收',
  rehash: '重算哈希',
};

const JOB_STATUS_LABELS: Record<JobStatus, string> = {
  queued: '排队中',
  running: '运行中',
  succeeded: '成功',
  failed: '失败',
  canceled: '已取消',
};

const JOB_STATUS_COLORS: Record<JobStatus, string> = {
  queued: 'gold',
  running: 'processing',
  succeeded: 'success',
  failed: 'error',
  canceled: 'default',
};

const QUALITY_LABELS: Record<string, string> = {
  fluent: '流畅',
  standard: '标准',
  hq: '高品质',
  lossless: '无损',
  hires: 'Hi-Res',
  lossless_ogg: '无损 Ogg',
};

const ENTRY_KIND_LABELS: Record<string, string> = {
  song: '歌曲',
  mv: 'MV',
};

function formatFileMeta(job: Job): string {
  const parts: string[] = [];
  if (job.file_codec) parts.push(job.file_codec);
  if (job.file_bitrate_kbps) parts.push(`${job.file_bitrate_kbps}kbps`);
  if (job.file_size_bytes) parts.push(formatBytes(job.file_size_bytes));
  return parts.join(' · ');
}

const JOB_STATUS_OPTIONS = (Object.keys(JOB_STATUS_LABELS) as JobStatus[]).map((status) => ({
  value: status,
  label: JOB_STATUS_LABELS[status],
}));

const JOB_TYPE_OPTIONS = (Object.keys(JOB_TYPE_LABELS) as JobType[]).map((type) => ({
  value: type,
  label: JOB_TYPE_LABELS[type],
}));

export function JobsPage() {
  const { message } = App.useApp();

  const [jobs, setJobs] = useState<Job[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [status, setStatus] = useState<JobStatus | undefined>();
  const [jobType, setJobType] = useState<JobType | undefined>();
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [clearing, setClearing] = useState(false);
  const [includeRunning, setIncludeRunning] = useState(false);
  const [clearingFinished, setClearingFinished] = useState(false);
  const [clearingAll, setClearingAll] = useState(false);

  const fetchJobs = useCallback(async () => {
    setLoading(true);
    try {
      const data = await listJobs({
        page,
        page_size: pageSize,
        status,
        job_type: jobType,
      });
      setJobs(Array.isArray(data.items) ? data.items : []);
      setTotal(typeof data.total === 'number' ? data.total : 0);
    } catch (err) {
      setJobs([]);
      setTotal(0);
      message.error(getErrorMessage(err, '任务列表加载失败'));
    } finally {
      setLoading(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, pageSize, status, jobType]);

  useEffect(() => {
    void fetchJobs();
  }, [fetchJobs]);

  const handleClearFinished = async () => {
    setClearingFinished(true);
    try {
      const data = await clearFinishedJobs(includeRunning);
      message.success(`已清除 ${data.deleted} 个已完成/失败的任务`);
      await fetchJobs();
    } catch (err) {
      message.error(getErrorMessage(err, '清除已完成任务失败'));
    } finally {
      setClearingFinished(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  };

  const handleClearAll = async () => {
    setClearingAll(true);
    try {
      const data = await clearAllJobs(includeRunning);
      message.success(`已清空 ${data.deleted} 个任务${includeRunning ? '' : '（运行中的任务保留）'}`);
      setSelectedIds([]);
      await fetchJobs();
    } catch (err) {
      message.error(getErrorMessage(err, '清空任务队列失败'));
    } finally {
      setClearingAll(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  };

  const handleDeleteSelected = async () => {
    if (selectedIds.length === 0) return;
    setClearing(true);
    try {
      const data = await deleteJobs(selectedIds, includeRunning);
      if (data.skipped.length > 0) {
        message.warning(
          `已清除 ${data.deleted} 个任务；${data.skipped.length} 个未清除（运行中的任务不能删除）`,
        );
      } else {
        message.success(`已清除 ${data.deleted} 个任务`);
      }
      setSelectedIds([]);
      await fetchJobs();
    } catch (err) {
      message.error(getErrorMessage(err, '清除任务失败'));
    } finally {
      setClearing(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  };

  const columns: TableProps<Job>['columns'] = [
    {
      title: '类型',
      dataIndex: 'job_type',
      key: 'job_type',
      width: 120,
      render: (value: JobType) => <Tag color="geekblue">{JOB_TYPE_LABELS[value] ?? value}</Tag>,
    },
    {
      title: '内容',
      key: 'content',
      width: 210,
      render: (_, record) => (
        <Space size={4} wrap>
          <Typography.Text>
            {record.variant_label ||
              (record.target_quality
                ? QUALITY_LABELS[record.target_quality] ?? record.target_quality
                : '—')}
          </Typography.Text>
          {record.force ? <Tag color="magenta">强制</Tag> : null}
        </Space>
      ),
    },
    {
      title: '条目',
      key: 'entry',
      width: 200,
      render: (_, record) =>
        record.entry_id ? (
          <Tooltip title={`条目 ID：${record.entry_id}`}>
            <Space size={4}>
              {record.entry_kind ? (
                <Tag color={record.entry_kind === 'mv' ? 'purple' : 'blue'}>
                  {ENTRY_KIND_LABELS[record.entry_kind] ?? record.entry_kind}
                </Tag>
              ) : null}
              <Typography.Text ellipsis className="ellipsis-cell">
                {record.entry_title || record.entry_id}
              </Typography.Text>
            </Space>
          </Tooltip>
        ) : (
          <Typography.Text type="secondary">—</Typography.Text>
        ),
    },
    {
      title: '源文件',
      key: 'source_file',
      width: 230,
      render: (_, record) => {
        if (!record.file_id) {
          return <Typography.Text type="secondary">—</Typography.Text>;
        }
        const meta = formatFileMeta(record);
        return (
          <Tooltip title={`文件 ID：${record.file_id}${meta ? `（${meta}）` : ''}`}>
            <Space direction="vertical" size={0}>
              <Typography.Text ellipsis className="ellipsis-cell">
                {record.file_name || record.file_id}
              </Typography.Text>
              {meta ? (
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {meta}
                </Typography.Text>
              ) : null}
            </Space>
          </Tooltip>
        );
      },
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 120,
      render: (_, record) => (
        <Space direction="vertical" size={2}>
          <Tag color={JOB_STATUS_COLORS[record.status]}>
            {JOB_STATUS_LABELS[record.status] ?? record.status}
          </Tag>
          {record.status === 'running' ? (
            <Progress
              percent={Math.max(0, Math.min(100, record.progress ?? 0))}
              size="small"
              showInfo={false}
              style={{ width: 92 }}
            />
          ) : null}
        </Space>
      ),
    },
    {
      title: '尝试次数',
      key: 'attempts',
      width: 110,
      render: (_, record) => (
        <Typography.Text type={record.attempts >= record.max_attempts ? 'danger' : undefined}>
          {record.attempts ?? 0} / {record.max_attempts ?? 0}
        </Typography.Text>
      ),
    },
    {
      title: '最近错误',
      dataIndex: 'last_error',
      key: 'last_error',
      width: 280,
      render: (value: string | null) =>
        value ? (
          <Tooltip title={value}>
            <Typography.Text type="danger" ellipsis className="ellipsis-cell">
              {value}
            </Typography.Text>
          </Tooltip>
        ) : (
          <Typography.Text type="secondary">—</Typography.Text>
        ),
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      key: 'created_at',
      width: 160,
      render: (value: number) => formatDateTime(value),
    },
    {
      title: '开始时间',
      dataIndex: 'started_at',
      key: 'started_at',
      width: 160,
      render: (value: number | null) => formatDateTime(value),
    },
    {
      title: '结束时间',
      dataIndex: 'finished_at',
      key: 'finished_at',
      width: 160,
      render: (value: number | null) => formatDateTime(value),
    },
  ];

  return (
    <Card title="任务队列">
      <Flex justify="space-between" align="center" wrap="wrap" gap={12} className="table-toolbar">
        <Space wrap>
          <Select<JobStatus>
            allowClear
            placeholder="全部状态"
            style={{ width: 130 }}
            value={status}
            options={JOB_STATUS_OPTIONS}
            onChange={(value) => {
              setStatus(value);
              setPage(1);
            }}
          />
          <Select<JobType>
            allowClear
            placeholder="全部类型"
            style={{ width: 150 }}
            value={jobType}
            options={JOB_TYPE_OPTIONS}
            onChange={(value) => {
              setJobType(value);
              setPage(1);
            }}
          />
          <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void fetchJobs()}>
            刷新
          </Button>
          <Popconfirm
            title={`清除全部已完成和失败的任务${includeRunning ? '（含运行中）' : ''}？`}
            description="删除所有成功与失败的任务记录；勾选「同时清除运行中的任务」时也会删掉运行中的任务（正在执行的 ffmpeg 不会中断）。"
            okText="清除"
            cancelText="取消"
            okButtonProps={{ danger: true }}
            onConfirm={() => void handleClearFinished()}
          >
            <Button danger icon={<ClearOutlined />} loading={clearingFinished}>
              清除已完成任务
            </Button>
          </Popconfirm>
          <Popconfirm
            title={`清除所选 ${selectedIds.length} 个任务？`}
            description={
              includeRunning
                ? '会删除所选任务（含运行中的任务；正在执行的 ffmpeg 不会中断）。'
                : '会从任务队列里删除所选任务；运行中的任务不会删除（勾选「同时清除运行中的任务」可一起清除）。'
            }
            okText="清除"
            cancelText="取消"
            okButtonProps={{ danger: true }}
            disabled={selectedIds.length === 0}
            onConfirm={() => void handleDeleteSelected()}
          >
            <Button
              danger
              icon={<DeleteOutlined />}
              loading={clearing}
              disabled={selectedIds.length === 0}
            >
              清除所选{selectedIds.length > 0 ? `（${selectedIds.length}）` : ''}
            </Button>
          </Popconfirm>
          <Popconfirm
            title={`清空任务队列${includeRunning ? '（含运行中）' : ''}？`}
            description={
              includeRunning
                ? '删除所有任务记录（包括运行中的；正在执行的 ffmpeg 不会中断）。'
                : '删除所有非运行中的任务记录；运行中的任务会保留（勾选「同时清除运行中的任务」可一起删除）。'
            }
            okText="清空"
            cancelText="取消"
            okButtonProps={{ danger: true }}
            onConfirm={() => void handleClearAll()}
          >
            <Button danger type="primary" icon={<DeleteOutlined />} loading={clearingAll}>
              清空任务队列
            </Button>
          </Popconfirm>
          <Checkbox
            checked={includeRunning}
            onChange={(event) => setIncludeRunning(event.target.checked)}
          >
            同时清除运行中的任务
          </Checkbox>
        </Space>
        <Typography.Text type="secondary">共 {total} 个任务</Typography.Text>
      </Flex>

      <Table<Job>
        rowKey="id"
        columns={columns}
        dataSource={jobs}
        loading={loading}
        scroll={{ x: 1700 }}
        rowSelection={{
          selectedRowKeys: selectedIds,
          preserveSelectedRowKeys: true,
          onChange: (keys) => setSelectedIds(keys as string[]),
        }}
        locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无任务" /> }}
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
  );
}
