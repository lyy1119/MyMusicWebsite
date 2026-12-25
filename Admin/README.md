# 音乐站管理后台（Admin）

独立的 React 管理后台前端，面向 `admin` 角色，使用 Vite + React 19 + TypeScript + Ant Design 5 构建。**非 PWA**：不包含 service worker、manifest 或离线缓存。

## 技术栈

- Vite 6 + React 19 + TypeScript
- Ant Design 5（`zhCN` 中文语言包、固定浅色主题、深色侧边栏）
- react-router-dom 7（`createBrowserRouter`，支持子路径直接刷新）
- axios（Bearer Token、401 自动刷新并重放请求）

## 环境要求

- Node.js ≥ 20（开发验证版本：Node 24 / npm 11）
- 后端 Go 服务默认监听 `http://127.0.0.1:8080`

## 安装

本机 npm 走代理时，使用下面的命令（缓存目录放在 `/tmp` 避免 EACCES）：

```bash
cd Admin
npm install --cache /tmp/npmcache \
  --proxy http://10.124.37.71:10808 \
  --https-proxy http://10.124.37.71:10808
```

网络直连的环境直接执行 `npm install` 即可。

## 开发

```bash
npm run dev
```

- 开发地址：<http://localhost:5174>
- `vite.config.ts` 已将 `/api` 原样代理到 `http://127.0.0.1:8080`（不做 rewrite，`npm run preview` 同样生效）
- 页面路由：`/login`、`/`、`/users`、`/settings`、`/audit`、`/jobs`

## 构建与预览

```bash
npm run build     # tsc --noEmit && vite build
npm run preview   # 本地预览 dist，端口 5174
npm run typecheck # 仅类型检查
```

构建产物位于 `Admin/dist/`。生产环境需要为 SPA 配置 fallback（未命中静态文件时返回 `index.html`），否则直接刷新 `/users` 等子路径会 404。

## 环境变量

复制 `.env.example` 为 `.env`（可选）：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `VITE_API_BASE` | `/api` | API 基础路径。开发时保持 `/api`，由 Vite 代理；仅当前后端不同源且已配置 CORS 时才改成完整 URL。 |

## 部署路径

管理后台按当前 URL 自动识别两种部署方式：

- 站点根路径：`/login`、`/users`……
- 后端内置挂载：后端（`internal/api/server.go`）默认把 `Admin/dist` 挂在 `/admin/`，此时页面路径为 `/admin/login`、`/admin/users` 等，路由 `basename` 会自动切换为 `/admin`。

静态资源仍以 `/assets/...` 引用；Go 后端的 `/admin/` 静态服务与顶层 fallback 均能正确返回这些文件。若改用 Nginx 将后台部署到其它子路径，需要同步调整 `vite.config.ts` 的 `base` 与 `src/utils/basePath.ts` 的识别规则。

## 目录结构

```text
Admin/
├── public/favicon.svg
├── src/
│   ├── api/
│   │   ├── client.ts       # axios 实例、Bearer、401 刷新重放、登录失效跳转
│   │   ├── types.ts        # 与后端 openapi.yaml 对齐的接口类型
│   │   ├── auth.ts         # 验证码 / 登录 / 登出 / 当前用户
│   │   ├── users.ts        # 用户管理
│   │   └── admin.ts        # 设置、审计、统计、任务、GC
│   ├── auth/
│   │   ├── token.ts        # access 内存 + sessionStorage，refresh 存 localStorage
│   │   ├── AuthContext.tsx # 会话恢复、登录、登出、角色校验
│   │   └── useAuth.ts
│   ├── components/
│   │   ├── AppLayout.tsx   # 深色侧边栏 + 顶栏 + 内容区
│   │   ├── RequireAuth.tsx # 路由守卫
│   │   └── tags.tsx        # 角色 / 状态 Tag
│   ├── pages/              # 登录、仪表盘、用户、设置、审计、任务、404
│   ├── utils/              # 时间/字节格式化、problem+json 错误提取、部署基路径
│   ├── App.tsx
│   ├── main.tsx
│   └── styles.css
├── .env.example
├── index.html
├── package.json
├── tsconfig.json
└── vite.config.ts
```

## 页面说明

- **登录 `/login`**：邮箱验证码（60 秒倒计时）与密码两个 Tab；登录后仅允许 `admin` 进入，非管理员会提示「该账号无管理权限」并调用登出接口、清理本地令牌。
- **仪表盘 `/`**：用户总数、待激活、媒资条目、占用存储、孤儿文件存储、排队/运行中任务等统计卡；角色分布；支持手动触发 GC。
- **用户管理 `/users`**：搜索、角色/状态筛选、分页；新建/编辑（handle 与邮箱仅新建可填）；上传配额支持 -1 无限制；删除二次确认。
- **站点设置 `/settings`**：站点名称、开放注册、默认上传配额、GC 保留小时数；未知设置键会原样保留并随 PATCH 回传。
- **审计日志 `/audit`**：按 action / target_type 过滤、分页；展开行显示格式化后的 `detail_json` 与 User-Agent。
- **任务队列 `/jobs`**：按状态/类型筛选、分页；展示进度、尝试次数、错误与时间；空列表显示空状态。

### 限制播放预读

最近核实于 2026-12-26

在「站点设置」调整起播缓冲和传输倍率。默认开启，音频为 10 秒和 1.2 倍，视频为 5 秒和 1.5 倍。频繁切歌时可适当降低起播秒数。遇到弱网或可变码率视频卡顿时可提高缓冲和倍率。保存后重新播放以发起新请求，关闭开关可恢复原传输方式。下载不受影响。

媒体库勾选歌曲或 MV 后可点击「生成 M3U8」。已有播放副本时只为现有档位生成封装。只有原声时先生成播放副本。需要替换旧编码时使用「强制重转」，每档成功后独立替换并立即封装，再开始下一档。可在任务页检查进度。刷新媒体库或打开详情可查看各档 M3U8 是否已关联。若封装失败，已发布的副本仍能用 Range 播放，可勾选条目重新生成 M3U8。原声只供下载，MV 原画规则不变。

在「站点设置 → 全站播放方式」切换「HLS 优先」（默认）和「仅 Stream」，点击保存。设置适用于歌曲和 MV，重启后保留。切换不打断当前播放。测试时刷新作品列表并重新选曲，避免旧队列沿用之前的设置。预读限速只对 Stream 生效，包括 HLS 回退。详见[播放预读与 Range 限速](../docs/architecture/audio-quality.md#6-播放预读与-range-限速)。

## 认证与错误处理

- 所有请求自动携带 `Authorization: Bearer <access_token>`。
- 401 时使用 `refresh_token` 刷新一次并重放原请求；并发 401 只触发一次刷新。刷新失败会清空令牌并跳转登录页。
- 后端 `application/problem+json` 会取 `title` + `detail`（以及首个字段错误）转成 antd `message` 展示。
- access token 放在内存变量中，同时以 `sessionStorage` 兜底刷新页面；refresh token 放在 `localStorage`。
- 时间字段按 Unix 秒处理，展示为本地时区 `YYYY-MM-DD HH:mm`。

## 后端配合事项

1. 生产/单进程部署时，确保 `/admin/*` 未命中静态文件时回落 `index.html`（当前 Go 实现已由顶层 fallback 覆盖，但 `/admin/` 内的未知路径尤其需要验证）。
2. PATCH `/api/admin/settings` 需要接受页面回传的完整对象（包含未知键）；本页不会丢弃后端下发的额外设置项。
3. 错误响应保持 `application/problem+json` 且至少包含 `title`，前端才能给出可读提示。
4. 非管理员账号登录会调用 `POST /api/auth/logout` 后再清理本地令牌，请保证该接口可正常返回 204。
