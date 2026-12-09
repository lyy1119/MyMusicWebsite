import { Tag } from 'antd';
import type { Role, UserStatus } from '../api/types';

export const ROLE_LABELS: Record<Role, string> = {
  admin: '管理员',
  user: '使用者',
  audience: '听众',
};

export const ROLE_COLORS: Record<Role, string> = {
  admin: 'gold',
  user: 'blue',
  audience: 'purple',
};

export const STATUS_LABELS: Record<UserStatus, string> = {
  pending: '待激活',
  active: '正常',
  suspended: '已停用',
};

export const STATUS_COLORS: Record<UserStatus, string> = {
  pending: 'orange',
  active: 'green',
  suspended: 'red',
};

export function RoleTag({ role }: { role: Role }) {
  return <Tag color={ROLE_COLORS[role]}>{ROLE_LABELS[role] ?? role}</Tag>;
}

export function StatusTag({ status }: { status: UserStatus }) {
  return <Tag color={STATUS_COLORS[status]}>{STATUS_LABELS[status] ?? status}</Tag>;
}
