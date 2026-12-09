/**
 * 主站 PWA 冒烟测试（Playwright + 全量 mock API，不依赖后端）。
 *
 * 前置：
 *   npm run build && npx vite preview --port 4173 &
 *   npm i -D playwright && npx playwright install chromium
 * 运行：
 *   node scripts/smoke.mjs
 * 环境变量：
 *   BASE_URL  预览服务地址，默认 http://127.0.0.1:4173
 *   SHOT_DIR  截图输出目录，默认系统临时目录下的 music-web-smoke
 */
import { mkdirSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { chromium } from 'playwright';

const BASE = process.env.BASE_URL || 'http://127.0.0.1:4173';
const SHOT_DIR = process.env.SHOT_DIR || path.join(os.tmpdir(), 'music-web-smoke');

const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

function makeWav(seconds = 60, sampleRate = 8000) {
  const samples = seconds * sampleRate;
  const buf = Buffer.alloc(44 + samples);
  buf.write('RIFF', 0);
  buf.writeUInt32LE(36 + samples, 4);
  buf.write('WAVE', 8);
  buf.write('fmt ', 12);
  buf.writeUInt32LE(16, 16);
  buf.writeUInt16LE(1, 20);
  buf.writeUInt16LE(1, 22);
  buf.writeUInt32LE(sampleRate, 24);
  buf.writeUInt32LE(sampleRate, 28);
  buf.writeUInt16LE(1, 32);
  buf.writeUInt16LE(8, 34);
  buf.write('data', 36);
  buf.writeUInt32LE(samples, 40);
  buf.fill(128, 44);
  return buf;
}

const WAV = makeWav(180);

const ME = {
  id: '11111111-1111-4111-8111-111111111111',
  handle: 'demo',
  email: 'demo@example.com',
  display_name: '演示管理员',
  role: 'admin',
  status: 'active',
  upload_limit_bytes: 1073741824,
  upload_used_bytes: 104857600,
  has_password: true,
  totp_enabled: false,
  last_login_at: 1735689600,
  created_at: 1735000000,
  updated_at: 1735689600,
  preferences: { color_scheme: 'auto', locale: 'zh-CN' },
  quota: { limit_bytes: 1073741824, used_bytes: 104857600 },
};

const FILE_REF = {
  id: 'f1',
  sha256: 'a'.repeat(64),
  size_bytes: 1024,
  mime_type: 'audio/mpeg',
  kind: 'audio',
  duration_ms: 215000,
};

const SONG = {
  id: 'e1',
  kind: 'song',
  title: '夜航',
  artist: '李四',
  album: '夏夜',
  duration_ms: 215000,
  status: 'ready',
  visibility: 'global',
  owner_id: 'u1',
  play_count: 12,
  qualities: ['hq', 'lossless'],
  has_mv: true,
  has_web_video: false,
  has_web_audio: true,
  cover_url: null,
  created_at: '2026-12-01T10:00:00Z',
};

const MV = {
  id: 'e2',
  kind: 'mv',
  title: '山海 MV',
  artist: '王五',
  album: null,
  duration_ms: 180000,
  status: 'ready',
  visibility: 'shared',
  owner_id: 'u1',
  play_count: 3,
  qualities: ['fluent', 'hq'],
  has_mv: true,
  has_web_video: true,
  has_web_audio: false,
  cover_url: null,
  created_at: 1733000000,
};

function relations() {
  const base = {
    is_primary: true,
    source: 'upload',
    file: FILE_REF,
  };
  return [
    { ...base, id: 'r1', role: 'audio', quality: 'hq' },
    { ...base, id: 'r2', role: 'video', quality: null },
    { ...base, id: 'r3', role: 'lyrics', quality: null },
  ];
}

const FULL = (summary) => ({
  ...summary,
  description: '测试用条目',
  admin_note: null,
  track_no: 1,
  release_year: 2025,
  genre: '电子',
  relations: relations(),
  updated_at: 1735689600,
});

const LRC = [
  '[ti:夜航]',
  '[ar:李四]',
  '[00:00.00]第一行歌词',
  '[00:02.50]第二行歌词',
  '[00:05.00]第三行歌词',
  '[00:08.00]第四行歌词',
].join('\n');

const HISTORY_ITEM = {
  entry_id: 'e1',
  entry: { id: 'e1', title: '夜航', artist: '李四', kind: 'song', duration_ms: 215000, cover_url: null },
  last_played_at: 1735689600,
  position_ms: 30000,
  duration_ms: 215000,
  play_count: 2,
  completed: false,
  progress: 0.14,
  source: 'global',
};

const calls = [];
const failures = [];
let stepNo = 0;

function json(route, status, body) {
  return route.fulfill({
    status,
    headers: { 'content-type': 'application/json; charset=utf-8' },
    body: JSON.stringify(body),
  });
}

async function handleApi(route) {
  const request = route.request();
  const url = new URL(request.url());
  const path = url.pathname;
  const method = request.method();
  const body = request.postData();
  calls.push({ method, path, search: url.search, body });

  if (path === '/api/auth/request-code' && method === 'POST') {
    return route.fulfill({ status: 202, body: '' });
  }
  if (path === '/api/auth/login' && method === 'POST') {
    return json(route, 200, {
      access_token: 'access-1',
      token_type: 'Bearer',
      expires_in: 900,
      refresh_token: 'refresh-1',
      refresh_expires_in: 2592000,
      user: { ...ME, preferences: undefined, quota: undefined },
    });
  }
  if (path === '/api/auth/refresh' && method === 'POST') {
    return json(route, 200, {
      access_token: 'access-2',
      token_type: 'Bearer',
      expires_in: 900,
      refresh_token: 'refresh-2',
      refresh_expires_in: 2592000,
      user: ME,
    });
  }
  if (path === '/api/auth/logout' && method === 'POST') {
    return route.fulfill({ status: 204, body: '' });
  }
  if (path === '/api/me' && method === 'GET') return json(route, 200, ME);
  if (path === '/api/me' && method === 'PATCH') {
    const patch = body ? JSON.parse(body) : {};
    if (patch.display_name) ME.display_name = patch.display_name;
    if (patch.color_scheme) ME.preferences.color_scheme = patch.color_scheme;
    return json(route, 200, ME);
  }

  if (path === '/api/media/entries' && method === 'GET') {
    const q = (url.searchParams.get('q') || '').toLowerCase();
    const kind = url.searchParams.get('kind');
    let items = [SONG, MV];
    if (kind) items = items.filter((item) => item.kind === kind);
    if (q) items = items.filter((item) => item.title.toLowerCase().includes(q));
    return json(route, 200, { items, total: items.length, page: 1, page_size: 24 });
  }
  if (path === '/api/media/entries' && method === 'POST') {
    const payload = body ? JSON.parse(body) : {};
    return json(route, 201, FULL({ ...SONG, id: 'e9', title: '新上传的歌', created_at: 1735689600, ...payload }));
  }

  const entryMatch = path.match(/^\/api\/media\/entries\/([^/]+)(?:\/(stream|cover|lyrics))?$/);
  if (entryMatch) {
    const id = entryMatch[1];
    const sub = entryMatch[2];
    const summary = [SONG, MV].find((item) => item.id === id);
    if (!summary) {
      return route.fulfill({
        status: 404,
        headers: { 'content-type': 'application/problem+json' },
        body: JSON.stringify({ title: '未找到', detail: '条目不存在' }),
      });
    }
    if (sub === 'cover') {
      return route.fulfill({ status: 200, headers: { 'content-type': 'image/png' }, body: PNG });
    }
    if (sub === 'stream') {
      return route.fulfill({
        status: 200,
        headers: {
          'content-type': 'audio/wav',
          'content-length': String(WAV.length),
          'accept-ranges': 'bytes',
        },
        body: WAV,
      });
    }
    if (sub === 'lyrics') {
      if (id === 'e2') {
        return route.fulfill({
          status: 404,
          headers: { 'content-type': 'application/problem+json' },
          body: JSON.stringify({ title: '暂无歌词' }),
        });
      }
      return route.fulfill({ status: 200, headers: { 'content-type': 'text/plain; charset=utf-8' }, body: LRC });
    }
    return json(route, 200, FULL(summary));
  }

  if (path === '/api/me/history' && method === 'POST') {
    return route.fulfill({ status: 204, body: '' });
  }
  if (path === '/api/me/history' && method === 'GET') {
    const status = url.searchParams.get('status');
    const items = status === 'all' || status === 'in_progress' ? [HISTORY_ITEM] : [HISTORY_ITEM];
    return json(route, 200, { items, total: items.length, page: 1, page_size: 20 });
  }
  if (path === '/api/me/history' && method === 'DELETE') {
    return route.fulfill({ status: 204, body: '' });
  }
  if (/^\/api\/me\/history\/[^/]+$/.test(path) && method === 'DELETE') {
    return route.fulfill({ status: 204, body: '' });
  }

  if (path === '/api/media/upload' && method === 'POST') {
    return json(route, 201, { file: FILE_REF, deduplicated: false });
  }

  console.log('  [mock] 未匹配请求:', method, path);
  return route.fulfill({
    status: 404,
    headers: { 'content-type': 'application/problem+json' },
    body: JSON.stringify({ title: 'mock 未实现', detail: `${method} ${path}` }),
  });
}

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

async function step(name, fn) {
  stepNo += 1;
  try {
    await fn();
    console.log(`PASS  ${stepNo}. ${name}`);
  } catch (error) {
    failures.push(`${name}: ${error.message}`);
    console.log(`FAIL  ${stepNo}. ${name}\n        ${error.message}`);
  }
}

function lastCall(method, path) {
  return [...calls].reverse().find((call) => call.method === method && call.path === path);
}

const browser = await chromium.launch({
  args: ['--no-sandbox', '--autoplay-policy=no-user-gesture-required', '--mute-audio'],
});
const context = await browser.newContext({
  serviceWorkers: 'block',
  viewport: { width: 390, height: 844 },
  locale: 'zh-CN',
});
const page = await context.newPage();
mkdirSync(SHOT_DIR, { recursive: true });
async function shot(name, options = {}) {
  await page.waitForTimeout(300);
  console.log(`        [shot ${name}] url=${new URL(page.url()).pathname}${new URL(page.url()).search}`);
  await page.screenshot({ path: path.join(SHOT_DIR, `${name}.png`), ...options });
}
const consoleErrors = [];
const notFound = [];
const navLog = [];
page.on('response', (response) => {
  if (response.status() === 404) notFound.push(response.url());
});
page.on('pageerror', (error) => consoleErrors.push(`pageerror: ${error.message}`));
page.on('framenavigated', (frame) => {
  if (frame === page.mainFrame()) navLog.push(`${Date.now() % 100000} ${new URL(frame.url()).pathname}`);
});
page.on('console', (message) => {
  if (message.type() !== 'error') return;
  const text = message.text();
  if (/service worker|ServiceWorker|sw\.js/i.test(text)) return;
  consoleErrors.push(`console: ${text}`);
});
await page.route(/\/api\//, handleApi);

try {
  await step('未登录访问 / 会跳到 /login', async () => {
    await page.goto(`${BASE}/songs`, { waitUntil: 'networkidle' });
    await page.waitForURL('**/login', { timeout: 8000 });
    await page.getByRole('heading', { name: '个人音乐站' }).waitFor();
  });

  await step('登录页：两个 Tab + 邮箱输入 + 获取验证码倒计时', async () => {
    assert((await page.getByRole('tab', { name: '邮箱验证码' }).count()) === 1, '缺少验证码 Tab');
    assert((await page.getByRole('tab', { name: '密码' }).count()) === 1, '缺少密码 Tab');
    await page.getByPlaceholder('you@example.com').fill('demo@example.com');
    await page.getByRole('button', { name: '获取验证码' }).click();
    await page.getByRole('button', { name: /后重发/ }).waitFor({ timeout: 5000 });
    assert(!!lastCall('POST', '/api/auth/request-code'), '未调用 request-code');
  });

  await step('邮箱验证码登录成功并回到资料库', async () => {
    await page.getByPlaceholder('6 位验证码').fill('123456');
    await page.getByRole('button', { name: '登录', exact: true }).click();
    await page.waitForURL('**/songs', { timeout: 8000 });
    await page.getByRole('heading', { name: '资料库' }).waitFor({ timeout: 8000 });
    await page.locator('.entry-card').first().waitFor();
    assert((await page.locator('.entry-card').count()) === 1, '歌曲列表应只有 1 条（MV 已拆到 /mv）');
    await shot('01-library-mobile');
    const stored = await page.evaluate(() => sessionStorage.getItem('pmusic_web_access_token'));
    assert(stored === 'access-1', 'access token 未写入 sessionStorage');
  });

  await step('资料库：搜索、歌曲/MV 分类与横向不溢出', async () => {
    await page.getByRole('searchbox', { name: '搜索资料库' }).fill('夜航');
    await page.waitForFunction(() => document.querySelectorAll('.entry-card').length === 1, null, { timeout: 5000 });
    await page.getByRole('searchbox', { name: '搜索资料库' }).fill('');
    await page.waitForFunction(() => document.querySelectorAll('.entry-card').length === 1, null, { timeout: 5000 });
    // 切到 MV 分类（/mv）
    await page.getByRole('tab', { name: 'MV' }).click();
    await page.waitForURL('**/mv', { timeout: 8000 });
    await page.waitForFunction(
      () => [...document.querySelectorAll('.entry-card')].some((el) => el.textContent.includes('山海 MV')),
      null,
      { timeout: 5000 },
    );
    // 回到歌曲分类（/songs）
    await page.getByRole('tab', { name: '歌曲' }).click();
    await page.waitForURL('**/songs', { timeout: 8000 });
    await page.waitForFunction(() => document.querySelectorAll('.entry-card').length === 1, null, { timeout: 5000 });
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    assert(overflow <= 1, `页面横向溢出 ${overflow}px`);
  });

  await step('播放页：标题、歌词、播放进度与高亮', async () => {
    await page.locator('.entry-card', { hasText: '夜航' }).click();
    await page.waitForURL('**/play/e1', { timeout: 8000 });
    await page.locator('.player__title').filter({ hasText: '夜航' }).waitFor();
    assert((await page.locator('.lyrics__line').count()) === 4, '歌词行数不是 4');
    await page.waitForFunction(
      () => {
        const audio = document.querySelector('audio');
        return !!audio && Number.isFinite(audio.duration) && audio.duration > 1;
      },
      null,
      { timeout: 10000 },
    );
    try {
      await page.waitForFunction(
        () => {
          const audio = document.querySelector('audio');
          return !!audio && !audio.paused && audio.currentTime > 0.2;
        },
        null,
        { timeout: 3000 },
      );
    } catch {
      // 自动播放被拦时，用一次显式 play() 兜底（测试浏览器已放开自动播放策略）
      await page.evaluate(() => document.querySelector('audio')?.play());
      await page.waitForFunction(
        () => {
          const audio = document.querySelector('audio');
          return !!audio && !audio.paused && audio.currentTime > 0.2;
        },
        null,
        { timeout: 8000 },
      );
    }
    await page.waitForFunction(() => document.querySelectorAll('.lyrics__line.is-active').length >= 1, null, {
      timeout: 5000,
    });
    const rangeValue = await page.locator('.player__range').inputValue();
    assert(Number(rangeValue) > 0, `进度条值未推进：${rangeValue}`);
  });

  await shot('03-play-mobile');

  await step('播放中每 15 秒上报一次进度', async () => {
    const countHistory = () => calls.filter((c) => c.method === 'POST' && c.path === '/api/me/history').length;
    const before = countHistory();
    await page.waitForTimeout(16500);
    const after = countHistory();
    assert(after > before, `15 秒内没有新增上报（${before} -> ${after}）`);
    const payload = JSON.parse(
      calls.filter((c) => c.method === 'POST' && c.path === '/api/me/history').pop().body,
    );
    assert(payload.duration_ms >= 59000, `定时上报总时长异常：${payload.duration_ms}`);
    assert(payload.position_ms > 10000, `定时上报位置异常：${payload.position_ms}`);
  });

  await step('点击歌词行 seek', async () => {
    await page.locator('.lyrics__line').nth(1).click();
    await page.waitForFunction(
      () => {
        const audio = document.querySelector('audio');
        return !!audio && Math.abs(audio.currentTime - 2.5) < 1.2;
      },
      null,
      { timeout: 5000 },
    );
  });

  await step('暂停时补报收听历史', async () => {
    await page.getByRole('button', { name: '暂停' }).click();
    await page.waitForFunction(() => document.querySelector('audio')?.paused === true, null, { timeout: 5000 });
    // 给 keepalive/axios 一点时间
    await page.waitForTimeout(400);
    const posted = calls.filter((call) => call.method === 'POST' && call.path === '/api/me/history');
    assert(posted.length >= 1, '暂停后没有上报 /api/me/history');
    const payload = JSON.parse(posted[posted.length - 1].body);
    assert(payload.entry_id === 'e1', '上报的 entry_id 不对');
    assert(payload.position_ms > 1000, '上报位置异常');
    assert(payload.duration_ms >= 59000, `上报总时长异常：${payload.duration_ms}`);
    assert(payload.source === 'global', `来源应为 global，实际 ${payload.source}`);
  });

  await step('历史页：列表 / 进度 / 继续播放带 ?t=', async () => {
    await page.goto(`${BASE}/history`, { waitUntil: 'networkidle' });
    await page.waitForURL('**/history', { timeout: 8000 });
    await page.locator('.history-row').first().waitFor();
    const text = await page.locator('.history-row').first().innerText();
    assert(text.includes('夜航'), '历史条目缺少标题');
    await page.getByRole('link', { name: '继续播放' }).click();
    await page.waitForURL('**/play/e1?t=30', { timeout: 8000 });
    await page.waitForFunction(
      () => {
        const audio = document.querySelector('audio');
        return !!audio && Math.abs(audio.currentTime - 30) < 2;
      },
      null,
      { timeout: 8000 },
    );
  });

  await shot('02-history-mobile');

  await step('MV 条目走 video 且无歌词提示', async () => {
    await page.goto(`${BASE}/mv`, { waitUntil: 'networkidle' });
    await page.locator('.entry-card', { hasText: '山海 MV' }).click();
    await page.waitForURL('**/play/e2', { timeout: 8000 });
    // 全局 <video> 被搬进播放页的大画面容器，且拉的是 kind=video 流
    await page.waitForFunction(
      () => {
        const video = document.querySelector('.player__stage video');
        const src = video?.getAttribute('src') || '';
        return !!video && src.includes('kind=video');
      },
      null,
      { timeout: 8000 },
    );
    await page.getByText('暂无歌词').waitFor({ timeout: 5000 });
  });

  await shot('04-play-mv-mobile');

  await step('上传页：选文件 → 直传 → 自动建条目', async () => {
    await page.locator('.tabbar__link', { hasText: '上传' }).click();
    await page.waitForURL('**/upload', { timeout: 8000 });
    await page.locator('input[type=file]').setInputFiles({
      name: 'demo.mp3',
      mimeType: 'audio/mpeg',
      buffer: Buffer.alloc(2048, 1),
    });
    await page.getByRole('button', { name: '开始上传' }).click();
    await page.getByText('已创建条目').waitFor({ timeout: 10000 });
    assert(!!lastCall('POST', '/api/media/upload'), '未调用 /api/media/upload');
    assert(!!lastCall('POST', '/api/media/entries'), '未调用建条目接口');
    await page.getByRole('link', { name: '去播放' }).waitFor();
  });

  await step('我的页：主题切换 / 改显示名称 / 退出登录', async () => {
    await page.locator('.tabbar__link', { hasText: '我的' }).click();
    await page.waitForURL('**/me', { timeout: 8000 });
    await page.getByText('@demo').waitFor();
    assert((await page.locator('.tabbar__link').count()) === 4, '管理员应有 4 个导航项');
    const patchResponse = page.waitForResponse(
      (response) => response.url().includes('/api/me') && response.request().method() === 'PATCH',
    );
    await page.getByRole('button', { name: '深色' }).click();
    await patchResponse;
    await page.waitForFunction(() => document.documentElement.dataset.theme === 'dark', null, { timeout: 5000 });
    const patch = lastCall('PATCH', '/api/me');
    assert(patch && JSON.parse(patch.body).color_scheme === 'dark', '主题未 PATCH 到 /api/me');
    const storedTheme = await page.evaluate(() => localStorage.getItem('pmusic_web_theme'));
    assert(storedTheme === 'dark', `主题未写入 localStorage：${storedTheme}`);
    await shot('05-me-dark-mobile');
    const nameInput = page.locator('.panel input.input').first();
    await nameInput.fill('夜航管理员');
    await page.getByRole('button', { name: '保存' }).click();
    await page.getByText('已保存').waitFor({ timeout: 5000 });
    await page.getByRole('button', { name: /退出登录/ }).click();
    await page.waitForURL('**/login', { timeout: 8000 });
  });

  await step('听众账号：无上传入口且上传页给出提示', async () => {
    ME.role = 'audience';
    await page.getByPlaceholder('you@example.com').fill('demo@example.com');
    await page.getByRole('button', { name: '获取验证码' }).click();
    await page.getByPlaceholder('6 位验证码').fill('654321');
    await page.getByRole('button', { name: '登录', exact: true }).click();
    await page.locator('.tabbar__link').first().waitFor({ timeout: 10000 });
    assert((await page.locator('.tabbar__link').count()) === 3, '听众应只有 3 个导航项');
    await page.goto(`${BASE}/upload`, { waitUntil: 'networkidle' });
    await page.getByText('听众账号暂不支持上传').waitFor({ timeout: 8000 });
  });

  await step('桌面宽度下资料库为 3 列', async () => {
    await page.setViewportSize({ width: 1200, height: 900 });
    await page.goto(`${BASE}/songs`, { waitUntil: 'networkidle' });
    await page.locator('.card-grid').waitFor({ timeout: 8000 });
    const columns = await page.evaluate(() => {
      const grid = document.querySelector('.card-grid');
      return grid ? getComputedStyle(grid).gridTemplateColumns.split(' ').filter(Boolean).length : 0;
    });
    assert(columns === 3, `桌面列数应为 3，实际 ${columns}`);
    await shot('06-library-desktop');
    await page.locator('.entry-card').first().click();
    await page.waitForURL('**/play/e1', { timeout: 8000 });
    await shot('07-play-desktop');
  });

  await step('manifest / sw / 图标可访问', async () => {
    for (const path of ['/manifest.webmanifest', '/sw.js', '/icons/icon-192.png', '/icons/icon-512.png']) {
      const response = await context.request.get(`${BASE}${path}`);
      assert(response.status() === 200, `${path} 返回 ${response.status()}`);
    }
    const manifest = await (await context.request.get(`${BASE}/manifest.webmanifest`)).json();
    assert(manifest.display === 'standalone', 'manifest display 不是 standalone');
    assert(manifest.icons.length >= 2, 'manifest 图标不足');
  });
} finally {
  await browser.close();
}

console.log('\n导航轨迹:', navLog.join(' -> '));
console.log('\n404 响应:', notFound.length ? notFound.join(', ') : '（无）');
// 预期内 404：mock 里 MV 无歌词、新建条目无封面（正好验证「暂无歌词」与占位色块）
const unexpected404 = notFound.filter(
  (url) => !/\/api\/media\/entries\/[^/]+\/(lyrics|cover)/.test(url),
);
if (unexpected404.length > 0) failures.push(`意外的 404：${unexpected404.join(', ')}`);
const noise = consoleErrors.filter((line) => !/favicon|Failed to load resource/.test(line));
if (noise.length > 0) {
  console.log('\n浏览器控制台/运行时错误:');
  for (const line of noise) console.log('  -', line);
}
console.log(`\n历史上报次数: ${calls.filter((c) => c.method === 'POST' && c.path === '/api/me/history').length}`);
console.log(`断言失败: ${failures.length}, 控制台错误: ${noise.length}`);
if (failures.length > 0 || noise.length > 0) {
  if (failures.length > 0) console.log(failures.join('\n'));
  process.exit(1);
}
console.log(`SMOKE OK（截图目录：${SHOT_DIR}）`);
