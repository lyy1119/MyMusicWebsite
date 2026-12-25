/** access token 只在当前标签页使用，refresh token 沿用两端各自的持久化键。 */
interface Tokens { access_token: string; refresh_token: string }

function read(key: string, local = false) {
  try {
    return (local ? localStorage : sessionStorage).getItem(key);
  } catch {
    return null;
  }
}

function write(key: string, value: string | null, local = false) {
  try {
    const storage = local ? localStorage : sessionStorage;
    if (value === null) storage.removeItem(key);
    else storage.setItem(key, value);
  } catch {
    // 禁用存储时仍可使用当前内存中的访问令牌。
  }
}

export function createTokenStore(prefix: string) {
  const accessKey = prefix + '_access_token';
  const refreshKey = prefix + '_refresh_token';
  let access = read(accessKey);
  let refresh = read(refreshKey, true);
  let persisted = refresh;
  let generation = 0;

  function save(tokens: Tokens) {
    access = tokens.access_token;
    refresh = tokens.refresh_token;
    write(accessKey, access);
    write(refreshKey, refresh, true);
    persisted = read(refreshKey, true);
  }

  // 其他标签页换号或退出后，当前页不得借用新的刷新令牌。
  function current() {
    return read(refreshKey, true) === persisted;
  }

  return {
    generation: () => generation,
    isCurrent: (id: number) => generation === id && current(),
    getAccessToken: () => access,
    getRefreshToken: () => current() ? refresh : null,
    setTokens(tokens: Tokens) {
      generation++;
      save(tokens);
    },
    renew(id: number, tokens: Tokens) {
      if (generation !== id || !current()) throw new Error('SESSION_CHANGED');
      save(tokens);
    },
    clear() {
      generation++;
      if (current()) write(refreshKey, null, true);
      access = null;
      refresh = null;
      persisted = null;
      write(accessKey, null);
    },
  };
}

export type TokenStore = ReturnType<typeof createTokenStore>;

/** 同一会话并发刷新只发一次。旧请求结束时不得移除新会话的任务。 */
export function createRefresh(store: TokenStore, post: (token: string) => Promise<Tokens>) {
  let pending: { id: number; promise: Promise<string> } | undefined;
  return function refreshSession(): Promise<string> {
    const id = store.generation();
    const token = store.getRefreshToken();
    if (!token) return Promise.reject(new Error('NO_REFRESH_TOKEN'));
    if (pending?.id === id) return pending.promise;
    const promise = post(token).then((tokens) => {
      store.renew(id, tokens);
      return tokens.access_token;
    }).finally(() => {
      if (pending?.promise === promise) pending = undefined;
    });
    pending = { id, promise };
    return promise;
  };
}

export interface SessionRequest {
  url?: string;
  sessionId?: number;
  _retry?: boolean;
  headers: { set(name: string, value: string): unknown };
}

const publicPaths = ['/auth/login', '/auth/request-code', '/auth/refresh'];

export function authorize(request: SessionRequest, store: TokenStore) {
  request.sessionId ??= store.generation();
  if (request.sessionId !== store.generation()) throw new Error('SESSION_CHANGED');
  if (publicPaths.some((path) => request.url?.includes(path))) return;
  const token = store.getAccessToken();
  if (token) request.headers.set('Authorization', 'Bearer ' + token);
}

/** 仅在原会话内重放一次，迟到的 401 不得注销后续登录者。 */
export async function retryUnauthorized(
  request: SessionRequest, store: TokenStore, refresh: () => Promise<string>, expire: () => void,
) {
  const id = request.sessionId;
  if (id === undefined || !store.isCurrent(id)) return false;
  if (request.url?.includes('/auth/logout') || publicPaths.some((path) => request.url?.includes(path))) return false;
  // 游客收到 401 只表示该资源要求登录，不能使并行的公开请求失效。
  if (!store.getAccessToken() && !store.getRefreshToken()) return false;
  if (!request._retry && store.getRefreshToken()) {
    request._retry = true;
    try {
      await refresh();
      return store.isCurrent(id);
    } catch {
      // 刷新期间可能已经退出或重新登录。
    }
  }
  if (store.isCurrent(id)) expire();
  return false;
}

export function tokenExpiresAt(token: string | null): number {
  const parts = token?.split('.');
  if (!parts || parts.length !== 3) return 0;
  try {
    const raw = parts[1].replace(/-/g, '+').replace(/_/g, '/');
    const payload = JSON.parse(atob(raw.padEnd(Math.ceil(raw.length / 4) * 4, '=')));
    return typeof payload.exp === 'number' ? payload.exp : 0;
  } catch {
    return 0;
  }
}
