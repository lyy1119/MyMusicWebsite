import { api } from './client';
import type {
  CreateUserRequest,
  ListUsersParams,
  UpdateUserRequest,
  User,
  UserPage,
} from './types';

export async function listUsers(params: ListUsersParams): Promise<UserPage> {
  const { data } = await api.get<UserPage>('/users', { params });
  return data;
}

export async function getUser(id: string): Promise<User> {
  const { data } = await api.get<User>(`/users/${encodeURIComponent(id)}`);
  return data;
}

export async function createUser(payload: CreateUserRequest): Promise<User> {
  const { data } = await api.post<User>('/users', payload);
  return data;
}

export async function updateUser(id: string, payload: UpdateUserRequest): Promise<User> {
  const { data } = await api.patch<User>(`/users/${encodeURIComponent(id)}`, payload);
  return data;
}

export async function deleteUser(id: string): Promise<void> {
  await api.delete(`/users/${encodeURIComponent(id)}`);
}
