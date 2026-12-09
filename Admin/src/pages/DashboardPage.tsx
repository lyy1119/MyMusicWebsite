import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Descriptions,
  Empty,
  Flex,
  Popconfirm,
  Progress,
  Row,
  Skeleton,
  Space,
  Tag,
  Typography,
} from 'antd';
import {
  ClockCircleOutlined,
  CloudServerOutlined,
  DeleteOutlined,
  SoundOutlined,
  ReloadOutlined,
  TeamOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons';
import { getStats, triggerGc } from '../api/admin';
import type { Role, Stats, StorageKind } from '../api/types';
import { formatBytes } from '../utils/format';
import { getErrorMessage } from '../utils/problem';

const ROLE_ROWS: { role: Role; label: string; color: string }[] = [
  { role: 'admin', label: '管理员', color: '#faad14' },
  { role: 'user', label: '使用者', color: '#1677ff' },
  { role: 'audience', label: '听众', color: '#722ed1' },
];

const KIND_LABELS: Record<string, string> = {
  audio: '音频',
  video: '视频',
  image: '图片',
  lyrics: '歌词',
  other: '其它',
};

function StatCard({
  title,
  value,
  hint,
  icon,
  color,
}: {
  title: string;
  value: React.ReactNode;
  hint?: React.ReactNode;
  icon: React.ReactNode;
  color: string;
}) {
  return (
    <Card className="stat-card">
      <Flex justify="space-between" align="flex-start" gap={16}>
        <div className="stat-main">
          <Typography.Text type="secondary">{title}</Typography.Text>
          <div className="stat-value">{value}</div>
          {hint ? <div className="stat-hint">{hint}</div> : null}
        </div>
        <span className="stat-icon" style={{ backgroundColor: `${color}1f`, color }}>
          {icon}
        </span>
      </Flex>
    </Card>
  );
}

export function DashboardPage() {
  const { message } = App.useApp();
  const [stats, setStats] = useState<Stats | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [gcLoading, setGcLoading] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setStats(await getStats());
    } catch (err) {
      setError(getErrorMessage(err, '统计数据加载失败'));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleGc = async () => {
    setGcLoading(true);
    try {
      const result = await triggerGc();
      message.success(`已入队 ${result.queued} 个垃圾回收任务`);
      await load();
    } catch (err) {
      message.error(getErrorMessage(err, '触发垃圾回收失败'));
    } finally {
      setGcLoading(false);
    }
  };

  if (!stats && loading) {
    return (
      <div className="page-stack">
        <Card>
          <Skeleton active paragraph={{ rows: 6 }} />
        </Card>
      </div>
    );
  }

  if (!stats) {
    return (
      <Alert
        type="error"
        showIcon
        message="统计数据加载失败"
        description={error ?? '请稍后重试'}
        action={
          <Button size="small" onClick={() => void load()}>
            重试
          </Button>
        }
      />
    );
  }

  const totalUsers = stats.users.total ?? 0;
  const roleCounts = stats.users.by_role ?? {};
  const roleDistribution = ROLE_ROWS.map((item) => {
    const count = roleCounts[item.role] ?? 0;
    return {
      ...item,
      count,
      percent: totalUsers > 0 ? Number(((count / totalUsers) * 100).toFixed(1)) : 0,
    };
  });

  const kindEntries = Object.entries(stats.storage.by_kind ?? {}) as [StorageKind, number][];

  return (
    <div className="page-stack">
      <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
        <Typography.Text type="secondary">站点实时概览</Typography.Text>
        <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void load()}>
          刷新数据
        </Button>
      </Flex>

      {error ? (
        <Alert
          type="error"
          showIcon
          closable
          message="统计数据刷新失败"
          description={error}
          onClose={() => setError(null)}
        />
      ) : null}

      <Row gutter={[16, 16]}>
        <Col xs={24} sm={12} xl={8}>
          <StatCard
            title="用户总数"
            value={totalUsers}
            hint="全部角色账号"
            icon={<TeamOutlined />}
            color="#1677ff"
          />
        </Col>
        <Col xs={24} sm={12} xl={8}>
          <StatCard
            title="待激活用户"
            value={stats.users.pending ?? 0}
            hint="尚未完成首次登录"
            icon={<ClockCircleOutlined />}
            color="#fa8c16"
          />
        </Col>
        <Col xs={24} sm={12} xl={8}>
          <StatCard
            title="媒资条目"
            value={stats.media.entries ?? 0}
            hint={`歌曲 ${stats.media.songs ?? 0} · MV ${stats.media.mvs ?? 0}`}
            icon={<SoundOutlined />}
            color="#13c2c2"
          />
        </Col>
        <Col xs={24} sm={12} xl={8}>
          <StatCard
            title="占用存储"
            value={formatBytes(stats.storage.total_bytes ?? 0)}
            hint="全部物理文件"
            icon={<CloudServerOutlined />}
            color="#2f54eb"
          />
        </Col>
        <Col xs={24} sm={12} xl={8}>
          <StatCard
            title="孤儿文件存储"
            value={formatBytes(stats.storage.orphaned_bytes ?? 0)}
            hint="可由垃圾回收清理"
            icon={<DeleteOutlined />}
            color="#eb2f96"
          />
        </Col>
        <Col xs={24} sm={12} xl={8}>
          <StatCard
            title="任务队列（排队 / 运行中）"
            value={`${stats.jobs.queued ?? 0} / ${stats.jobs.running ?? 0}`}
            hint={`24 小时失败 ${stats.jobs.failed_24h ?? 0} 个`}
            icon={<UnorderedListOutlined />}
            color="#fa541c"
          />
        </Col>
      </Row>

      <Row gutter={[16, 16]}>
        <Col xs={24} lg={14}>
          <Card
            title="角色分布"
            extra={<Typography.Text type="secondary">共 {totalUsers} 个账号</Typography.Text>}
            className="full-height-card"
          >
            {totalUsers === 0 ? (
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无用户数据" />
            ) : (
              <div className="role-distribution">
                {roleDistribution.map((item) => (
                  <div className="role-row" key={item.role}>
                    <div className="role-label">
                      <span className="role-dot" style={{ backgroundColor: item.color }} />
                      {item.label}
                    </div>
                    <Progress
                      percent={item.percent}
                      strokeColor={item.color}
                      format={() => `${item.count} 人`}
                    />
                  </div>
                ))}
              </div>
            )}
          </Card>
        </Col>

        <Col xs={24} lg={10}>
          <Card title="内容与存储" className="full-height-card">
            <Descriptions
              column={2}
              size="small"
              items={[
                { key: 'entries', label: '条目数', children: stats.media.entries ?? 0 },
                { key: 'songs', label: '歌曲', children: stats.media.songs ?? 0 },
                { key: 'mvs', label: 'MV', children: stats.media.mvs ?? 0 },
                { key: 'failed', label: '24h 失败任务', children: stats.jobs.failed_24h ?? 0 },
              ]}
            />
            <div className="storage-kinds">
              <Typography.Text type="secondary">存储构成</Typography.Text>
              <div className="storage-kind-tags">
                {kindEntries.length > 0 ? (
                  <Space wrap size={[8, 8]}>
                    {kindEntries.map(([kind, bytes]) => (
                      <Tag key={kind}>
                        {KIND_LABELS[kind] ?? kind}：{formatBytes(bytes)}
                      </Tag>
                    ))}
                  </Space>
                ) : (
                  <Typography.Text type="secondary">暂无存储明细</Typography.Text>
                )}
              </div>
            </div>
          </Card>
        </Col>
      </Row>

      <Card title="维护操作">
        <Flex justify="space-between" align="center" wrap="wrap" gap={16}>
          <div>
            <Typography.Text strong>垃圾回收（GC）</Typography.Text>
            <div>
              <Typography.Text type="secondary">
                扫描孤儿文件并排队删除，任务异步执行；不影响仍被引用的文件。
              </Typography.Text>
            </div>
          </div>
          <Popconfirm
            title="触发垃圾回收"
            description="将扫描所有孤儿文件并加入删除队列，是否继续？"
            okText="触发"
            cancelText="取消"
            onConfirm={() => {
              void handleGc();
            }}
          >
            <Button danger icon={<DeleteOutlined />} loading={gcLoading}>
              手动触发 GC
            </Button>
          </Popconfirm>
        </Flex>
      </Card>
    </div>
  );
}
