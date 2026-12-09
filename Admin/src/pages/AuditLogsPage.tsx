import { useCallback, useEffect, useState } from 'react';
import {
  App,
  Button,
  Card,
  Empty,
  Flex,
  Input,
  Space,
  Table,
  Tag,
  Tooltip,
  Typography,
  type TableProps,
} from 'antd';
import { ReloadOutlined, SearchOutlined } from '@ant-design/icons';
import { listAuditLogs } from '../api/admin';
import type { AuditLog } from '../api/types';
import { formatDateTime } from '../utils/format';
import { getErrorMessage } from '../utils/problem';

interface AuditFilters {
  action?: string;
  target_type?: string;
}

function renderIdentifier(value: string | null, emptyText: string) {
  if (!value) {
    return <Typography.Text type="secondary">{emptyText}</Typography.Text>;
  }
  const display = value.length > 14 ? `${value.slice(0, 8)}…${value.slice(-4)}` : value;
  return (
    <Tooltip title={value}>
      <span className="mono">{display}</span>
    </Tooltip>
  );
}

function formatJson(value: unknown): string {
  if (value === null || value === undefined) return '（空）';
  try {
    return JSON.stringify(value, null, 2) ?? String(value);
  } catch {
    return String(value);
  }
}

export function AuditLogsPage() {
  const { message } = App.useApp();

  const [items, setItems] = useState<AuditLog[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [actionInput, setActionInput] = useState('');
  const [targetInput, setTargetInput] = useState('');
  const [filters, setFilters] = useState<AuditFilters>({});

  const fetchLogs = useCallback(async () => {
    setLoading(true);
    try {
      const data = await listAuditLogs({
        page,
        page_size: pageSize,
        action: filters.action,
        target_type: filters.target_type,
      });
      setItems(data.items);
      setTotal(data.total);
    } catch (err) {
      setItems([]);
      setTotal(0);
      message.error(getErrorMessage(err, '审计日志加载失败'));
    } finally {
      setLoading(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, pageSize, filters]);

  useEffect(() => {
    void fetchLogs();
  }, [fetchLogs]);

  const applyFilters = () => {
    setPage(1);
    setFilters({
      action: actionInput.trim() || undefined,
      target_type: targetInput.trim() || undefined,
    });
  };

  const resetFilters = () => {
    setActionInput('');
    setTargetInput('');
    setPage(1);
    setFilters({});
  };

  const columns: TableProps<AuditLog>['columns'] = [
    {
      title: '时间',
      dataIndex: 'created_at',
      key: 'created_at',
      width: 160,
      render: (value: number) => formatDateTime(value),
    },
    {
      title: '操作者',
      dataIndex: 'actor_id',
      key: 'actor_id',
      width: 150,
      render: (value: string | null) => renderIdentifier(value, '系统 / 匿名'),
    },
    {
      title: '动作',
      dataIndex: 'action',
      key: 'action',
      width: 180,
      render: (value: string) => <Tag color="blue">{value}</Tag>,
    },
    {
      title: '目标类型',
      dataIndex: 'target_type',
      key: 'target_type',
      width: 130,
      render: (value: string | null) =>
        value ? <Tag>{value}</Tag> : <Typography.Text type="secondary">—</Typography.Text>,
    },
    {
      title: '目标 ID',
      dataIndex: 'target_id',
      key: 'target_id',
      width: 180,
      render: (value: string | null) => renderIdentifier(value, '—'),
    },
    {
      title: 'IP',
      dataIndex: 'client_ip',
      key: 'client_ip',
      width: 140,
      render: (value: string | null) =>
        value ? <span className="mono">{value}</span> : <Typography.Text type="secondary">—</Typography.Text>,
    },
  ];

  return (
    <Card title="审计日志">
      <Flex justify="space-between" align="center" wrap="wrap" gap={12} className="table-toolbar">
        <Space wrap>
          <Input
            value={actionInput}
            placeholder="动作，如 user.update"
            allowClear
            style={{ width: 210 }}
            onChange={(event) => setActionInput(event.target.value)}
            onPressEnter={applyFilters}
          />
          <Input
            value={targetInput}
            placeholder="目标类型，如 user"
            allowClear
            style={{ width: 190 }}
            onChange={(event) => setTargetInput(event.target.value)}
            onPressEnter={applyFilters}
          />
          <Button type="primary" icon={<SearchOutlined />} onClick={applyFilters}>
            查询
          </Button>
          <Button onClick={resetFilters}>重置</Button>
          <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void fetchLogs()}>
            刷新
          </Button>
        </Space>
        <Typography.Text type="secondary">共 {total} 条</Typography.Text>
      </Flex>

      <Table<AuditLog>
        rowKey="id"
        columns={columns}
        dataSource={items}
        loading={loading}
        scroll={{ x: 1000 }}
        locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无审计日志" /> }}
        expandable={{
          columnWidth: 48,
          rowExpandable: () => true,
          expandedRowRender: (record) => (
            <div className="audit-detail">
              <Typography.Text strong>detail_json</Typography.Text>
              <pre className="audit-json">{formatJson(record.detail_json)}</pre>
              <Typography.Text type="secondary" className="mono">
                User-Agent：{record.user_agent ?? '—'}
              </Typography.Text>
            </div>
          ),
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
  );
}
