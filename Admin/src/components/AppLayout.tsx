import { useEffect, useMemo, useState } from 'react';
import { Avatar, Button, Layout, Menu, Popconfirm, Space, Tag, Typography, App, type MenuProps } from 'antd';
import {
  CloudUploadOutlined,
  CustomerServiceOutlined,
  DashboardOutlined,
  FileSearchOutlined,
  LogoutOutlined,
  MenuFoldOutlined,
  MenuUnfoldOutlined,
  SoundOutlined,
  SettingOutlined,
  TeamOutlined,
  UnorderedListOutlined,
  UserAddOutlined,
} from '@ant-design/icons';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import { Badge } from 'antd';
import { countPendingRegistrations } from '../api/registrations';
import { useAuth } from '../auth/useAuth';
import { stripBasename } from '../utils/basePath';
import { RoleTag } from './tags';

const { Header, Sider, Content } = Layout;

/** 静态菜单定义；「注册审核」的角标在渲染时动态拼。 */
const BASE_MENU_ITEMS: MenuProps['items'] = [
  { key: '/', icon: <DashboardOutlined />, label: '仪表盘' },
  { key: '/upload', icon: <CloudUploadOutlined />, label: '上传' },
  { key: '/library', icon: <CustomerServiceOutlined />, label: '媒资库' },
  { key: '/registrations', icon: <UserAddOutlined />, label: '注册审核' },
  { key: '/users', icon: <TeamOutlined />, label: '用户管理' },
  { key: '/settings', icon: <SettingOutlined />, label: '站点设置' },
  { key: '/audit', icon: <FileSearchOutlined />, label: '审计日志' },
  { key: '/jobs', icon: <UnorderedListOutlined />, label: '任务队列' },
];

function buildMenuItems(pending: number): MenuProps['items'] {
  return (BASE_MENU_ITEMS ?? []).map((item) => {
    if (!item || !('key' in item) || item.key !== '/registrations') return item;
    return {
      ...item,
      label: (
        <span>
          注册审核
          {pending > 0 ? <Badge count={pending} size="small" style={{ marginLeft: 8 }} /> : null}
        </span>
      ),
    };
  });
}

const PAGE_TITLES: Record<string, string> = {
  '/': '仪表盘',
  '/upload': '上传',
  '/library': '媒资库',
  '/registrations': '注册审核',
  '/users': '用户管理',
  '/settings': '站点设置',
  '/audit': '审计日志',
  '/jobs': '任务队列',
};

function resolveSelectedKey(pathname: string): string {
  if (pathname === '/') return '/';
  const matched = BASE_MENU_ITEMS?.find(
    (item) => item && 'key' in item && typeof item.key === 'string' && item.key !== '/' && pathname.startsWith(item.key),
  );
  return matched && 'key' in matched && typeof matched.key === 'string' ? matched.key : '/';
}

function resolveTitle(pathname: string): string {
  if (PAGE_TITLES[pathname]) return PAGE_TITLES[pathname];
  const key = resolveSelectedKey(pathname);
  return PAGE_TITLES[key] ?? '管理后台';
}

export function AppLayout() {
  const [collapsed, setCollapsed] = useState(false);
  const { user, logout } = useAuth();
  const { message } = App.useApp();
  const navigate = useNavigate();
  const location = useLocation();

  // 待审注册数：侧边栏角标，30 秒轮询一次
  const [pendingRegistrations, setPendingRegistrations] = useState(0);
  useEffect(() => {
    let cancelled = false;
    const load = () => {
      countPendingRegistrations()
        .then((n) => {
          if (!cancelled) setPendingRegistrations(n);
        })
        .catch(() => undefined);
    };
    load();
    const timer = window.setInterval(load, 30_000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [location.pathname]);

  const menuItems = useMemo(
    () => buildMenuItems(pendingRegistrations),
    [pendingRegistrations],
  );

  const selectedKey = resolveSelectedKey(stripBasename(location.pathname));
  const pageTitle = resolveTitle(stripBasename(location.pathname));

  const handleLogout = async () => {
    await logout();
    message.success('已退出登录');
    navigate('/login', { replace: true });
  };

  return (
    <Layout className="app-shell">
      <Sider
        collapsible
        collapsed={collapsed}
        onCollapse={setCollapsed}
        breakpoint="lg"
        collapsedWidth={64}
        width={220}
        theme="dark"
        trigger={null}
        className="app-sider"
      >
        <div className="app-logo">
          <SoundOutlined className="app-logo-icon" />
          {!collapsed && <span className="app-logo-text">音乐站管理</span>}
        </div>
        <Menu
          theme="dark"
          mode="inline"
          selectedKeys={[selectedKey]}
          items={menuItems}
          onClick={({ key }) => navigate(key)}
        />
      </Sider>

      <Layout>
        <Header className="app-header">
          <Space size={12}>
            <Button
              type="text"
              aria-label={collapsed ? '展开菜单' : '收起菜单'}
              icon={collapsed ? <MenuUnfoldOutlined /> : <MenuFoldOutlined />}
              onClick={() => setCollapsed((value) => !value)}
            />
            <Typography.Text strong className="app-page-title">
              {pageTitle}
            </Typography.Text>
          </Space>

          <Space size={12} wrap={false}>
            {user && (
              <>
                <Avatar className="app-avatar">{user.handle.slice(0, 1).toUpperCase()}</Avatar>
                <div className="app-user-meta">
                  <span className="app-user-name">{user.display_name || user.handle}</span>
                  <span className="app-user-handle">@{user.handle}</span>
                </div>
                <RoleTag role={user.role} />
                <Tag bordered={false} color="green">
                  已登录
                </Tag>
              </>
            )}
            <Popconfirm
              title="退出登录"
              description="确定要退出当前管理后台吗？"
              okText="退出"
              cancelText="取消"
              onConfirm={() => {
                void handleLogout();
              }}
            >
              <Button type="text" danger icon={<LogoutOutlined />}>
                退出登录
              </Button>
            </Popconfirm>
          </Space>
        </Header>

        <Content className="app-content">
          <div className="app-page-container">
            <Outlet />
          </div>
        </Content>
      </Layout>
    </Layout>
  );
}
