import { useCallback, useEffect, useState } from 'react';
import {
  App,
  Button,
  Card,
  Checkbox,
  Empty,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tooltip,
  Typography,
  type TableProps,
} from 'antd';
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { createUser, deleteUser, listUsers, updateUser } from '../api/users';
import type {
  CreateUserRequest,
  Role,
  UpdateUserRequest,
  User,
  UserStatus,
} from '../api/types';
import { useAuth } from '../auth/useAuth';
import { ROLE_LABELS, RoleTag, STATUS_LABELS, StatusTag } from '../components/tags';
import { formatBytes, formatDateTime, formatQuota } from '../utils/format';
import { getErrorMessage } from '../utils/problem';

interface UserFormValues {
  handle: string;
  email: string;
  display_name?: string;
  role: Role;
  status?: UserStatus;
  upload_limit_bytes?: number | null;
  password?: string;
  password_change_locked?: boolean;
}

const ROLE_OPTIONS = (Object.keys(ROLE_LABELS) as Role[]).map((role) => ({
  value: role,
  label: ROLE_LABELS[role],
}));

const STATUS_OPTIONS = (Object.keys(STATUS_LABELS) as UserStatus[]).map((status) => ({
  value: status,
  label: STATUS_LABELS[status],
}));

const EDIT_STATUS_OPTIONS = [
  { value: 'pending', label: `${STATUS_LABELS.pending}（仅展示）`, disabled: true },
  { value: 'active', label: STATUS_LABELS.active },
  { value: 'suspended', label: STATUS_LABELS.suspended },
];

export function UsersPage() {
  const { message } = App.useApp();
  const { user: currentUser } = useAuth();

  const [users, setUsers] = useState<User[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [keyword, setKeyword] = useState('');
  const [query, setQuery] = useState('');
  const [role, setRole] = useState<Role | undefined>();
  const [status, setStatus] = useState<UserStatus | undefined>();

  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<User | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [unlimitedQuota, setUnlimitedQuota] = useState(true);
  const [form] = Form.useForm<UserFormValues>();
  const selectedRole = Form.useWatch('role', form);

  const fetchUsers = useCallback(async () => {
    setLoading(true);
    try {
      const data = await listUsers({
        page,
        page_size: pageSize,
        q: query || undefined,
        role,
        status,
      });
      setUsers(data.items);
      setTotal(data.total);
    } catch (err) {
      setUsers([]);
      setTotal(0);
      message.error(getErrorMessage(err, '用户列表加载失败'));
    } finally {
      setLoading(false);
    }
    // message 来自 antd App context，生命周期内稳定，不放进依赖避免多余请求
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, pageSize, query, role, status]);

  useEffect(() => {
    void fetchUsers();
  }, [fetchUsers]);

  // Modal 中的表单在首次打开时才挂载，打开后再填充值。
  useEffect(() => {
    if (!modalOpen) return;
    if (editing) {
      setUnlimitedQuota(editing.upload_limit_bytes < 0);
      form.setFieldsValue({
        handle: editing.handle,
        email: editing.email,
        display_name: editing.display_name ?? '',
        role: editing.role,
        status: editing.status,
        upload_limit_bytes: editing.upload_limit_bytes,
        password_change_locked: editing.password_change_locked === true,
      });
    } else {
      setUnlimitedQuota(true);
      form.resetFields();
      form.setFieldsValue({
        handle: '',
        email: '',
        display_name: '',
        role: 'user',
        upload_limit_bytes: -1,
      });
    }
  }, [modalOpen, editing, form]);

  const openCreate = () => {
    setEditing(null);
    setModalOpen(true);
  };

  const openEdit = (record: User) => {
    setEditing(record);
    setModalOpen(true);
  };

  const closeModal = () => {
    if (submitting) return;
    setModalOpen(false);
  };

  const handleSubmit = async (values: UserFormValues) => {
    const limit = unlimitedQuota ? -1 : Number(values.upload_limit_bytes ?? 0);
    setSubmitting(true);

    try {
      if (editing) {
        const payload: UpdateUserRequest = {};
        const displayName = values.display_name?.trim() ?? '';
        if (displayName !== (editing.display_name ?? '')) {
          payload.display_name = displayName;
        }
        if (values.role !== editing.role) {
          payload.role = values.role;
        }
        if (
          values.status &&
          values.status !== 'pending' &&
          values.status !== editing.status
        ) {
          payload.status = values.status;
        }
        if (limit !== editing.upload_limit_bytes) {
          payload.upload_limit_bytes = limit;
        }
        if ((values.password_change_locked === true) !== (editing.password_change_locked === true)) {
          payload.password_change_locked = values.password_change_locked === true;
        }
        const email = values.email?.trim().toLowerCase() ?? '';
        if (email && email !== (editing.email ?? '').toLowerCase()) {
          payload.email = email;
        }

        if (Object.keys(payload).length === 0) {
          message.info('没有需要保存的修改');
          setModalOpen(false);
          return;
        }

        const updated = await updateUser(editing.id, payload);
        message.success(`用户 ${updated.handle} 已更新`);
        await fetchUsers();
      } else {
        const payload: CreateUserRequest = {
          handle: values.handle.trim(),
          email: values.email.trim(),
          role: values.role,
          upload_limit_bytes: limit,
        };
        const displayName = values.display_name?.trim();
        if (displayName) payload.display_name = displayName;
        const password = values.password?.trim();
        if (password) payload.password = password;

        const created = await createUser(payload);
        message.success(`用户 ${created.handle} 已创建`);

        if (page !== 1) setPage(1);
        else await fetchUsers();
      }

      setModalOpen(false);
    } catch (err) {
      message.error(getErrorMessage(err, editing ? '更新用户失败' : '创建用户失败'));
    } finally {
      setSubmitting(false);
    }
  };

  const handleDelete = async (record: User) => {
    try {
      await deleteUser(record.id);
      message.success(`用户 ${record.handle} 已删除`);
      if (users.length === 1 && page > 1) {
        setPage(page - 1);
      } else {
        await fetchUsers();
      }
    } catch (err) {
      message.error(getErrorMessage(err, '删除用户失败'));
    }
  };

  const columns: TableProps<User>['columns'] = [
    {
      title: 'handle',
      dataIndex: 'handle',
      key: 'handle',
      width: 190,
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <Space size={6}>
            <Typography.Text strong>{record.handle}</Typography.Text>
            {record.id === currentUser?.id ? <Typography.Text type="secondary">(我)</Typography.Text> : null}
          </Space>
          {record.display_name ? (
            <Typography.Text type="secondary" className="cell-secondary">
              {record.display_name}
            </Typography.Text>
          ) : null}
        </Space>
      ),
    },
    {
      title: '邮箱',
      dataIndex: 'email',
      key: 'email',
      width: 220,
      ellipsis: true,
    },
    {
      title: '角色',
      dataIndex: 'role',
      key: 'role',
      width: 100,
      render: (value: Role) => <RoleTag role={value} />,
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 100,
      render: (value: UserStatus) => <StatusTag status={value} />,
    },
    {
      title: '上传配额',
      dataIndex: 'upload_limit_bytes',
      key: 'upload_limit_bytes',
      width: 170,
      render: (_, record) => (
        <Space direction="vertical" size={0}>
          <Typography.Text>{formatQuota(record.upload_limit_bytes)}</Typography.Text>
          <Typography.Text type="secondary" className="cell-secondary">
            已用 {formatBytes(record.upload_used_bytes)}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '最近登录',
      dataIndex: 'last_login_at',
      key: 'last_login_at',
      width: 160,
      render: (value: number | null) => formatDateTime(value),
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      key: 'created_at',
      width: 160,
      render: (value: number) => formatDateTime(value),
    },
    {
      title: '操作',
      key: 'actions',
      width: 130,
      fixed: 'right',
      render: (_, record) => {
        const isSelf = record.id === currentUser?.id;
        return (
          <Space size={0}>
            <Button type="link" size="small" onClick={() => openEdit(record)}>
              编辑
            </Button>
            {isSelf ? (
              <Tooltip title="不能删除当前登录账号">
                <Button type="link" size="small" danger disabled>
                  删除
                </Button>
              </Tooltip>
            ) : (
              <Popconfirm
                title="删除用户"
                description={`确定删除用户 ${record.handle} 吗？该操作会级联删除其歌单与媒资条目。`}
                okText="删除"
                cancelText="取消"
                okButtonProps={{ danger: true }}
                onConfirm={() => {
                  void handleDelete(record);
                }}
              >
                <Button type="link" size="small" danger>
                  删除
                </Button>
              </Popconfirm>
            )}
          </Space>
        );
      },
    },
  ];

  return (
    <Card>
      <Flex justify="space-between" align="center" wrap="wrap" gap={12} className="table-toolbar">
        <Space wrap>
          <Input.Search
            value={keyword}
            placeholder="搜索 handle / 邮箱 / 显示名"
            allowClear
            style={{ width: 260 }}
            onChange={(event) => {
              const value = event.target.value;
              setKeyword(value);
              if (!value && query) {
                setQuery('');
                setPage(1);
              }
            }}
            onSearch={(value) => {
              setQuery(value.trim());
              setPage(1);
            }}
          />
          <Select<Role>
            allowClear
            placeholder="全部角色"
            style={{ width: 120 }}
            value={role}
            options={ROLE_OPTIONS}
            onChange={(value) => {
              setRole(value);
              setPage(1);
            }}
          />
          <Select<UserStatus>
            allowClear
            placeholder="全部状态"
            style={{ width: 120 }}
            value={status}
            options={STATUS_OPTIONS}
            onChange={(value) => {
              setStatus(value);
              setPage(1);
            }}
          />
          <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void fetchUsers()}>
            刷新
          </Button>
        </Space>

        <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>
          新建用户
        </Button>
      </Flex>

      <Table<User>
        rowKey="id"
        columns={columns}
        dataSource={users}
        loading={loading}
        scroll={{ x: 1300 }}
        locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无匹配用户" /> }}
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

      <Modal
        title={editing ? `编辑用户 ${editing.handle}` : '新建用户'}
        open={modalOpen}
        onCancel={closeModal}
        onOk={() => form.submit()}
        okText={editing ? '保存' : '创建'}
        cancelText="取消"
        confirmLoading={submitting}
        maskClosable={!submitting}
        keyboard={!submitting}
        width={560}
      >
        <Form<UserFormValues>
          form={form}
          layout="vertical"
          preserve={false}
          requiredMark={false}
          onFinish={(values) => {
            void handleSubmit(values);
          }}
        >
          {editing ? (
            <>
              <Form.Item label="handle">
                <Input value={editing.handle} disabled />
              </Form.Item>
              <Form.Item
                name="email"
                label="邮箱"
                rules={[
                  { required: true, message: '请输入邮箱' },
                  { type: 'email', message: '请输入有效的邮箱地址' },
                ]}
                extra="用于接收登录验证码与审核通知，改完立即生效"
              >
                <Input placeholder="user@example.com" />
              </Form.Item>
              <Form.Item
                name="password"
                label="初始密码"
                rules={[{ min: 8, message: '至少 8 位' }]}
                extra="可留空：留空则该账号只能用邮箱验证码登录，登录后自行设置密码"
              >
                <Input.Password placeholder="留空则不设置密码" autoComplete="new-password" />
              </Form.Item>
            </>
          ) : (
            <>
              <Form.Item
                name="handle"
                label="handle"
                rules={[
                  { required: true, message: '请输入 handle' },
                  {
                    pattern: /^[A-Za-z0-9_-]{2,32}$/,
                    message: '2–32 位字母、数字、下划线或短横线',
                  },
                ]}
              >
                <Input placeholder="例如 lyy，创建后不可修改" maxLength={32} />
              </Form.Item>
              <Form.Item
                name="email"
                label="邮箱"
                rules={[
                  { required: true, message: '请输入邮箱' },
                  { type: 'email', message: '请输入有效的邮箱地址' },
                ]}
              >
                <Input placeholder="user@example.com" />
              </Form.Item>
            </>
          )}

          <Form.Item name="display_name" label="显示名">
            <Input placeholder="可选" maxLength={64} />
          </Form.Item>

          <Form.Item
            name="role"
            label="角色"
            rules={[{ required: true, message: '请选择角色' }]}
          >
            <Select options={ROLE_OPTIONS} />
          </Form.Item>

          {editing ? (
            <Form.Item
              name="password_change_locked"
              label="禁止修改密码"
              valuePropName="checked"
              extra="开启后该账号不能在「设置 → 账号」里改密码（已设置密码的也不会变）；管理员仍可在后台直接设置密码。"
            >
              <Switch checkedChildren="已禁止" unCheckedChildren="允许" />
            </Form.Item>
          ) : null}

          {editing ? (
            <Form.Item name="status" label="状态">
              <Select options={EDIT_STATUS_OPTIONS} />
            </Form.Item>
          ) : (
            <Typography.Paragraph type="secondary" className="form-hint">
              新用户创建后状态为「待激活」，首次使用邮箱验证码登录即可激活。
            </Typography.Paragraph>
          )}

          <Form.Item
            name="upload_limit_bytes"
            label="上传配额（字节）"
            extra={
              <Space direction="vertical" size={2}>
                <Checkbox
                  checked={unlimitedQuota}
                  onChange={(event) => {
                    const checked = event.target.checked;
                    setUnlimitedQuota(checked);
                    if (checked) {
                      form.setFieldValue('upload_limit_bytes', -1);
                    } else if ((form.getFieldValue('upload_limit_bytes') ?? -1) < 0) {
                      form.setFieldValue('upload_limit_bytes', 0);
                    }
                  }}
                >
                  无限制（-1）
                </Checkbox>
                <Typography.Text type="secondary">
                  {selectedRole === 'audience'
                    ? 'audience 角色的上传配额由后端强制为 0。'
                    : '单位字节；不勾选时请填写不小于 0 的整数。'}
                </Typography.Text>
              </Space>
            }
            rules={[
              {
                validator: async (_, value) => {
                  if (unlimitedQuota) return;
                  if (value === null || value === undefined) {
                    throw new Error('请输入上传配额');
                  }
                  if (!Number.isInteger(value) || value < 0) {
                    throw new Error('请输入不小于 0 的整数');
                  }
                },
              },
            ]}
          >
            <InputNumber
              min={-1}
              precision={0}
              step={1024 * 1024}
              style={{ width: '100%' }}
              disabled={unlimitedQuota}
              placeholder="例如 1073741824（1 GiB）"
            />
          </Form.Item>
        </Form>
      </Modal>
    </Card>
  );
}
