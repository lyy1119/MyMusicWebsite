import { api } from './client';

/** 站点公开配置（登录前可读） */
export interface PublicConfig {
  site_name: string;
  /** 后台「站点设置 → 开放注册」开关 */
  registration_open: boolean;
}

export async function getPublicConfig(): Promise<PublicConfig> {
  const { data } = await api.get<PublicConfig>('/config');
  return data;
}
