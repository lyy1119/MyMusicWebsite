import { useCallback, useEffect, useState } from 'react';
import {
  App,
  Button,
  Card,
  Empty,
  Input,
  Segmented,
  Space,
  Table,
  Tag,
  Typography,
  type TableProps,
} from 'antd';
import { CheckOutlined, CloseOutlined, ReloadOutlined } from '@ant-design/icons';
import {
  approveRegistration,
  listRegistrations,
  rejectRegistration,
} from '../api/registrations';
import type { RegistrationRequest } from '../api/types';
import { formatDateTime } from '../utils/format';
import { getErrorMessage } from '../utils/problem';

type StatusFilter = 'pending' | 'approved' | 'rejected';

const STATUS_TAG: Record<RegistrationRequest['status'], { color: string; label: string }> = {
  pending: { color: 'gold', label: '待审核' },
  approved: { color: 'green', label: '已通过' },
  rejected: { color: 'red', label: '已拒绝' },
};

/**
 * 注册审核：访客在站内提交申请后出现在这里，管理员同意/拒绝。
 * 同意后直接创建 active 用户（不设密码，用户用邮箱验证码登录后自行设置）。
 */
export function RegistrationsPage() {
  const { message, modal } = App.useApp();
  const [status, setStatus] = useState<StatusFilter>('pending');
  const [items, setItems] = useState<RegistrationRequest[]>([]);
  const [total, setTotal] = useState(0);
  const [pending, setPending] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [loading, setLoading] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);

  const fetchList = useCallback(async () => {
    setLoading(true);
    try {
      const data = await listRegistrations({ status, page, page_size: pageSize });
      setItems(data.items);
      setTotal(data.total);
      setPending(data.pending);
    } catch (err) {
      message.error(getErrorMessage(err, '加载注册申请失败'));
    } finally {
      setLoading(false);
    }
  }, [status, page, pageSize, message]);

  useEffect(() => {
    void fetchList();
  }, [fetchList]);

  const handleApprove = async (record: RegistrationRequest) => {
    setBusyId(record.id);
    try {
      await approveRegistration(record.id);
      message.success(`已通过：${record.handle}`);
      await fetchList();
    } catch (err) {
      message.error(getErrorMessage(err, '通过失败'));
    } finally {
      setBusyId(null);
    }
  };

  const handleReject = (record: RegistrationRequest) => {
    let reason = '';
    // 用 App.useApp() 的 modal（上下文版）：React 19 下静态 Modal.confirm 不可用
    modal.confirm({
      title: `拒绝 ${record.handle} 的申请？`,
      content: (
        <Space direction="vertical" size={8} style={{ width: '100%' }}>
          <Typography.Text type="secondary">拒绝理由会记录在申请里（可选）。</Typography.Text>
          <Input.TextArea
            rows={3}
            maxLength={200}
            placeholder="例如：不认识该申请人"
            onChange={(event) => {
              reason = event.target.value;
            }}
          />
        </Space>
      ),
      okText: '拒绝',
      okButtonProps: { danger: true },
      cancelText: '取消',
      onOk: async () => {
        setBusyId(record.id);
        try {
          await rejectRegistration(record.id, reason.trim() || undefined);
          message.success(`已拒绝：${record.handle}`);
          await fetchList();
        } catch (err) {
          message.error(getErrorMessage(err, '拒绝失败'));
        } finally {
          setBusyId(null);
        }
      },
    });
  };

  const columns: TableProps<RegistrationRequest>['columns'] = [
    {
      title: '用户 ID',
      dataIndex: 'handle',
      key: 'handle',
      width: 180,
      render: (_, record) => <Typography.Text strong>@{record.handle}</Typography.Text>,
    },
    {
      title: '邮箱',
      dataIndex: 'email',
      key: 'email',
      width: 240,
      render: (value: string) => <Typography.Text copyable>{value}</Typography.Text>,
    },
    {
      title: '留言',
      dataIndex: 'note',
      key: 'note',
      render: (value: string | null) =>
        value ? <Typography.Text>{value}</Typography.Text> : <Typography.Text type="secondary">—</Typography.Text>,
    },
    {
      title: '提交时间',
      dataIndex: 'created_at',
      key: 'created_at',
      width: 170,
      render: (value: string) => formatDateTime(Number(value)),
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 120,
      render: (value: RegistrationRequest['status'], record) => (
        <Space direction="vertical" size={2}>
          <Tag color={STATUS_TAG[value].color}>{STATUS_TAG[value].label}</Tag>
          {value === 'rejected' && record.reject_reason ? (
            <Typography.Text type="secondary" className="cell-secondary">
              {record.reject_reason}
            </Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 200,
      render: (_, record) =>
        record.status === 'pending' ? (
          <Space>
            <Button
              type="primary"
              size="small"
              icon={<CheckOutlined />}
              loading={busyId === record.id}
              onClick={() => void handleApprove(record)}
            >
              同意
            </Button>
            <Button
              danger
              size="small"
              icon={<CloseOutlined />}
              disabled={busyId === record.id}
              onClick={() => handleReject(record)}
            >
              拒绝
            </Button>
          </Space>
        ) : (
          <Typography.Text type="secondary">已处理</Typography.Text>
        ),
    },
  ];

  return (
    <Space direction="vertical" size={16} style={{ width: '100%' }}>
      <Card>
        <Space wrap align="center" style={{ width: '100%', justifyContent: 'space-between' }}>
          <Space wrap align="center">
            <Segmented
              value={status}
              onChange={(value) => {
                setStatus(value as StatusFilter);
                setPage(1);
              }}
              options={[
                { value: 'pending', label: `待审核${pending > 0 ? ` (${pending})` : ''}` },
                { value: 'approved', label: '已通过' },
                { value: 'rejected', label: '已拒绝' },
              ]}
            />
            <Typography.Text type="secondary">
              访客在登录页「申请注册」提交后会出现在这里，同意后即可用邮箱验证码登录。
            </Typography.Text>
          </Space>
          <Button icon={<ReloadOutlined />} onClick={() => void fetchList()} loading={loading}>
            刷新
          </Button>
        </Space>
      </Card>

      <Card>
        <Table<RegistrationRequest>
          rowKey="id"
          size="middle"
          loading={loading}
          columns={columns}
          dataSource={items}
          locale={{ emptyText: <Empty description="没有申请" /> }}
          pagination={{
            current: page,
            pageSize,
            total,
            showSizeChanger: true,
            showTotal: (n) => `共 ${n} 条`,
            onChange: (nextPage, nextSize) => {
              setPage(nextPage);
              setPageSize(nextSize);
            },
          }}
        />
      </Card>
    </Space>
  );
}
