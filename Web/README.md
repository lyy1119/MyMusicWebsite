# 个人音乐站 · 主站 PWA（Web/）

面向全部登录用户（管理员 / 使用者 / 听众）的听歌前端：资料库、播放页、收听历史、上传、个人设置。
按 Readme 1.5 的硬要求做成 PWA —— 可安装到桌面/手机，页面 DOM 与 CSS 保持极简，不引入 UI 组件库。

- 技术栈：Vite 6 + React 19 + TypeScript（strict）+ react-router-dom 7 + axios + tus-js-client 4
- 样式：纯原生 CSS，CSS 变量实现 light / dark 主题，移动优先（单列卡片 → 桌面 2–3 列）
- PWA：`vite-plugin-pwa`（`generateSW` / `registerType: 'autoUpdate'`），manifest + service worker

## 目录结构

```
Web/
├── index.html                 # 入口（含首屏主题内联脚本，避免闪白/闪黑）
├── vite.config.ts             # Vite + PWA manifest / workbox 运行时缓存
├── tsconfig.json
├── package.json
├── .env.example               # VITE_API_BASE（可选）
├── scripts/
│   ├── gen-icons.mjs          # 纯 Node 生成 192/512/maskable PNG 图标（无第三方依赖）
│   └── smoke.mjs              # 可选：Playwright 端到端冒烟测试（全量 mock API，不依赖后端）
├── public/
│   ├── favicon.svg
│   └── icons/{icon-192,icon-512,icon-maskable-512}.png
└── src/
    ├── main.tsx / App.tsx     # 挂载、路由（页面级 lazy 分包）、ScrollToTop
    ├── api/
    │   ├── client.ts          # axios 实例（baseURL /api）、401 单飞刷新重放、媒体 URL 拼装
    │   ├── types.ts           # 后端契约类型
    │   ├── auth.ts / me.ts / entries.ts / history.ts / upload.ts
    ├── auth/
    │   ├── token.ts           # access=sessionStorage、refresh=localStorage
    │   ├── context.ts / AuthProvider.tsx / useAuth.ts
    │   └── RequireAuth.tsx    # 路由守卫 + 登录来源记忆
    ├── components/            # AppShell、Cover、EntryCard、Icon、Feedback
    ├── pages/                 # Login / Library / Play / History / Upload / Me / NotFound
    ├── theme/
    │   ├── theme.ts           # 主题解析、持久化、跟随系统
    │   └── theme.css          # light/dark CSS 变量（:root / [data-theme]）
    ├── utils/                 # format / lrc / media / problem / queue
    └── styles.css             # 全部样式（CSS 变量 + 移动优先）
```

## 本地开发

```bash
cd Web
npm install
npm run dev          # http://localhost:5173
```

开发服务器把 `/api` 原样代理到 `http://127.0.0.1:8080`（后端 Go 服务），因此前端不需要处理 CORS。

> 在内网/受限网络下安装依赖时可显式带代理：
> `npm install --cache /tmp/npmcache --proxy http://<proxy> --https-proxy http://<proxy>`

### 环境变量

复制 `.env.example` 为 `.env`（可选）：

```bash
# 默认同源 /api，无需设置；跨域部署时填完整地址
VITE_API_BASE=
```

## 构建与部署

```bash
npm run build        # tsc --noEmit && vite build → Web/dist
npm run preview      # 本地预览构建产物（同样代理 /api）
npm run typecheck    # 仅类型检查
```

产物：

```
dist/index.html
dist/assets/*.js|css        # 首屏仅加载核心 chunk，其余页面按路由懒加载
dist/manifest.webmanifest
dist/registerSW.js
dist/sw.js + dist/workbox-*.js
dist/icons/*.png
```

部署要点：

1. 把 `dist/` 作为静态目录挂到站点根路径（`base: '/'`）。
2. **必须**把非静态资源路径回退到 `index.html`（SPA history 路由），但 `/api/*` 要排除。nginx 示例：

   ```nginx
   root /srv/music/web;
   location /api/ {
     proxy_pass http://127.0.0.1:8080;
     proxy_set_header Host $host;
     proxy_http_version 1.1;
     # 媒体流要支持 Range，且不要缓冲大文件
     proxy_buffering off;
   }
   location / {
     try_files $uri $uri/ /index.html;
   }
   ```

3. Service Worker 只在 **HTTPS 或 localhost** 生效；HTTP 下页面可用，但没有离线与安装能力。
4. 更新：`autoUpdate` 模式 + `skipWaiting/clientsClaim`，新版本 SW 接管后刷新即生效；`cleanupOutdatedCaches` 自动清理旧缓存。

### PWA 配置细节

- manifest：`name=个人音乐站`、`short_name=音乐站`、`display=standalone`、`start_url=/`、`scope=/`、
  `theme_color/background_color=#14121f`、`lang=zh-CN`、`orientation=portrait`，
  图标 192/512（purpose `any`）+ 512（purpose `maskable`）。
- 预缓存：`**/*.{js,css,html,svg,png,ico,woff2}`（应用外壳，共约 490 KiB）。
- 运行时缓存：
  - `/api/media/entries/{id}/cover` → `NetworkFirst`（超时 4s，最多 200 条 / 7 天）
  - `/api/media/entries/{id}/lyrics` → `NetworkFirst`（超时 4s，最多 100 条 / 7 天）
  - `/api/media/entries/{id}/stream` → `NetworkOnly`（音频/视频体积大且依赖 Range，**不缓存**）
  - `/api/media/uploads/**` → `NetworkOnly`（上传会话）
- 导航回退 `/index.html`，并 denylist `^/api/`，避免接口 404 被替换成 HTML。
- 图标由 `node scripts/gen-icons.mjs` 生成（纯 Node + zlib 手写 PNG 编码，4× 超采样抗锯齿），改配色/图形后重跑即可。

## 页面与行为

| 路由 | 说明 |
| --- | --- |
| `/login` | 站点名 + 两个 Tab（邮箱验证码 / 密码）。验证码 60 秒倒计时；登录成功回跳来源页；听众账号也可登录。 |
| `/` | 资料库：搜索（350ms 防抖）、歌曲/MV 筛选、排序（最近/最早添加、最多播放、标题），封面卡片列表，移动端单列 / 桌面 2–3 列，空状态与「加载更多」。 |
| `/play/:id` | 播放页：大封面、标题/艺术家/专辑、音质 Tag、可拖动进度条、播放/暂停、上下首（依据进入时的列表顺序，无列表则单曲循环）、LRC 歌词高亮+自动滚动、MV 可切视频。 |
| `/history` | 最近收听：全部/未听完/已听完筛选，进度条，继续播放（`/play/:id?t=秒`），单条删除与清空。 |
| `/upload` | 仅 admin/user：选择文件后按大小自动走 `POST /media/upload`（≤32MB）或 tus 分片（8MB/片），展示进度/服务端处理阶段，完成后自动建条目并给出结果卡片。听众显示提示。 |
| `/me` | handle/邮箱/角色/状态、上传配额进度条、修改 display_name、主题（浅色/深色/跟随系统，写入账号偏好并镜像 localStorage）、退出登录。 |

播放页的进度上报：

- 播放中每 **15 秒** `POST /api/me/history` 一次（`position_ms` 取当前播放位置，`duration_ms` 取媒体总时长，`source` 按来源：资料库=`global`、历史沿用原来源、直接打开=`direct`）。
- 暂停、切歌、页面卸载/切后台时各补报一次；卸载路径用 `fetch keepalive`（`sendBeacon` 无法带 Authorization 头）。
- 同一位置 5 秒内去重，避免暂停/切歌连发重复记录。
- 进入时优先用 `?t=秒`，否则用 `GET /api/me/history?status=in_progress` 里同一条目的 `position_ms` 续播。

## 与后端契约的对接要点

- 除公开接口外所有请求带 `Authorization: Bearer <access_token>`；`access_token` 过期时用 `refresh_token` **单飞刷新**并重放原请求（并发 401 只刷新一次）。
- `<audio>/<video>/<img>` 无法自定义请求头，因此封面的 `access_token` 走查询参数（`cover` / `stream` / `lyrics` 三个接口后端支持）。
- axios 实例**不设置默认 Content-Type**：否则 axios 会把 `FormData` 序列化成 JSON，multipart 上传失败。
- tus 上传的 `Authorization` 只在 `onBeforeRequest` 里 `req.setHeader` 一次；不使用 `headers` 选项，避免浏览器发出重复的同名头导致 401。分片 8MB，失败按 `retryDelays` 重试，完成后轮询 `GET /api/media/uploads/{id}/result` 直到 `completed`。
- 错误统一按 `application/problem+json` 解析（`title` / `detail` / `errors[0]`）展示为中文提示。

### 已知歧义与处理方式

1. **时间字段类型**：openapi 里 `created_at` 等写作 integer，实现也可能返回 RFC3339 字符串，前端统一用 `toMillis()` 兼容秒/毫秒/字符串。
2. **历史条目结构**：契约里 `history.entry` 是精简对象（`{id,title,artist,kind,duration_ms,cover_url}`），与 `MediaEntrySummary` 不完全一致，`api/types.ts` 用独立 `HistoryEntryRef` 描述，避免误用。
3. **播放页队列**：`location.state` 刷新即丢失；丢失时退化为单曲循环，符合「没有列表就单曲循环」。
4. **`playlist_id`**：本轮没有歌单页面，`RecordHistoryPayload.playlist_id` 仅在 `location.state.playlist_id` 存在时透传。
5. **`logout`**：请求仍带 Bearer（便于后端吊销 refresh token），但不参与 401 刷新重放；即使接口失败也会清本地会话。
6. **上传阈值**：`file.size > 32MB` 走 tus，`≤32MB` 走 multipart；与后端 32MB 单请求上限对齐。
7. **歌词**：`text/plain` 的 LRC；404 视为「暂无歌词」，解析失败提示「歌词加载失败」，`[offset:±ms]`、一行多时间戳均已处理。
8. **主题**：以 `user_preferences.color_scheme` 为账号级真源，登录/刷新时同步到 localStorage；PATCH 失败会回退本地主题并提示。

## 界面预览

冒烟测试（mock 数据）截图：

| 资料库（移动） | 播放页（移动） | 我的 · 深色（移动） | 资料库（桌面） |
| --- | --- | --- | --- |
| ![资料库移动端](docs/screenshots/library-mobile.png) | ![播放页移动端](docs/screenshots/play-mobile.png) | ![深色主题](docs/screenshots/me-dark-mobile.png) | ![桌面端](docs/screenshots/library-desktop.png) |

## 可选：端到端冒烟测试

`scripts/smoke.mjs` 用 Playwright 驱动真实 Chromium，**在脚本内 mock 全部 `/api`**，因此不需要后端即可跑通登录、播放、历史上报、上传建条目、主题、权限等 15 项检查（详见下方验收记录）。

```bash
cd Web
npm run build
npx vite preview --port 4173 &      # 或复用 npm run preview（默认 5173）
npm i -D playwright && npx playwright install chromium

node scripts/smoke.mjs              # BASE_URL 可覆盖预览地址
```

截图默认落在系统临时目录的 `music-web-smoke/`，可用 `SHOT_DIR` 指定。

## 验收记录

本机（Debian 12 / Node 24 / npm 11）实测：

```text
$ npm install --cache /tmp/npmcache --proxy http://<proxy> --https-proxy http://<proxy>
added 380 packages in 26s

$ npm run build
tsc --noEmit && vite build
✓ 153 modules transformed
dist/index.html                    1.69 kB │ gzip:   0.87 kB
dist/assets/index-*.css           20.57 kB │ gzip:   4.82 kB
dist/assets/index-*.js           336.85 kB │ gzip: 110.50 kB   （React 19 + router + axios 核心）
dist/assets/PlayPage-*.js         10.85 kB │ gzip:   4.34 kB
dist/assets/UploadPage-*.js       68.72 kB │ gzip:  19.47 kB   （tus-js-client，按需加载）
dist/assets/{Library,History,Login,Me}Page-*.js  4.4–4.7 kB 各
PWA v1.3.0 · generateSW · precache 25 entries (493.91 KiB)
dist/ 合计约 592 KiB
```

端到端冒烟（`scripts/smoke.mjs`，Chromium headless 159，全部 `/api` 由脚本内 mock 提供）15 项全过：

1. 未登录访问 `/` 跳 `/login`，来源页被记住
2. 登录页两个 Tab；发码后按钮进入 60 秒倒计时
3. 邮箱验证码登录成功回到资料库；token 写入 sessionStorage
4. 资料库搜索/清空、移动端无横向溢出
5. 播放页标题、歌词、自动播放与进度推进
6. 播放中每 15 秒上报一次 `/api/me/history`
7. 点歌词行 seek 生效
8. 暂停补报一次（`entry_id` / `position_ms` / `duration_ms` / `source` 均校验）
9. 历史页列表、进度、「继续播放」带 `?t=秒` 且完成定位
10. MV 条目用 `<video>`、歌词 404 显示「暂无歌词」
11. 上传：选文件 → 直传 → 自动建条目 → 结果卡片
12. 我的页主题切深色（写入账号偏好 + localStorage）、改显示名称、退出登录
13. 听众账号无上传入口，`/upload` 显示提示
14. 桌面 1200px 下资料库为 3 列
15. manifest / sw.js / 图标可访问

另：`sw.js` 在真实浏览器中完成注册并接管页面（scope `/`），断网后重新打开 `/login` 仍能从预缓存渲染外壳（NetworkOnly 的音频流不参与缓存）。

浏览器要求：支持 ES2020、CSS `color-mix()` / `mask-image` / `dvh` 的现代浏览器（Chrome/Edge 109+、Safari 16.4+、Firefox 113+）。
不支持 `color-mix` 时导航栏退化为纯色背景，其余功能不受影响。
