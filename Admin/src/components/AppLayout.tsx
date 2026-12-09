import { useState } from 'react';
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
} from '@ant-design/icons';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import { useAuth } from '../auth/useAuth';
import { stripBasename } from '../utils/basePath';
import { RoleTag } from './tags';

const { Header, Sider, Content } = Layout;

const MENU_ITEMS: MenuProps['items'] = [
  { key: '/', icon: <DashboardOutlined />, label: '仪表盘' },
  { key: '/upload', icon: <CloudUploadOutlined />, label: '上传' },
  { key: '/library', icon: <CustomerServiceOutlined />, label: '媒资库' },
  { key: '/users', icon: <TeamOutlined />, label: '用户管理' },
  { key: '/settings', icon: <SettingOutlined />, label: '站点设置' },
  { key: '/audit', icon: <FileSearchOutlined />, label: '审计日志' },
  { key: '/jobs', icon: <UnorderedListOutlined />, label: '任务队列' },
];

const PAGE_TITLES: Record<string, string> = {
  '/': '仪表盘',
  '/upload': '上传',
  '/library': '媒资库',
  '/users': '用户管理',
  '/settings': '站点设置',
  '/audit': '审计日志',
  '/jobs': '任务队列',
};

function resolveSelectedKey(pathname: string): string {
  if (pathname === '/') return '/';
  const matched = MENU_ITEMS?.find(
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
          items={MENU_ITEMS}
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
