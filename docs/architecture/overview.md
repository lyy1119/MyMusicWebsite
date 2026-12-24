# 系统架构与源码索引

[开发指南](../../DEVELOPMENT.md) · [源码组织与维护](../development/coding-standards.md)

## 运行时边界

生产环境中，Go ServeMux 将 `/` 交给 `Web/dist`（React PWA），将 `/admin/` 交给 `Admin/dist`（React + Ant Design），在 `/api/` 提供接口。

项目按模块化单体组织。下图表示主要协作关系，后台转码和回收都运行在 Go 服务进程中。

```mermaid
flowchart TD
  Main["main.go"] --> Config["config 配置"]
  Main --> API["api.Server 与 HTTP 路由"]
  Main --> GC["jobs 文件回收"]
  API --> Auth["auth 身份验证"]
  Auth --> Cache["cache 临时状态"]
  API --> Store["store 数据与事务"]
  GC --> Store
  API --> Mail["mail 验证邮件"]
  API --> Worker["api/worker.go 转码调度"]
  Worker --> Store
  Worker --> Media["media 媒体处理"]
  Media --> FF["FFmpeg / FFprobe"]
```

[main.go](../../main.go) 加载配置、检查数据目录、打开数据库并迁移、装配缓存与认证、初始化管理员、启动回收和转码任务，再启动 HTTP 服务。Go 程序嵌入 schema，两个前端构建目录单独部署。配置定义见 [internal/config](../../internal/config)。

| 修改目标 | 先看这里 |
| --- | --- |
| 路由、中间件、SPA 回退 | [internal/api/server.go](../../internal/api/server.go) |
| 登录、注册审核、账号 | `internal/api/{auth_handlers,registrations,users}.go`、`internal/{auth,mail,cache}` |
| 上传、建条目、换源、封面、MV | `internal/api/{upload,upload_tus,upload_tus_http,entry_create,entry_source,entry_cover,extract,mvlinks}.go` |
| 档位选择、转码、响度 | `internal/api/{qualities,worker,loudness}.go`、`internal/media` |
| 歌单、历史、歌词、下载 | `internal/api/{playlists,history,lyrics,download}.go` |
| 持久化、迁移、文件回收 | `internal/store`、`internal/jobs/gc.go`、[schema.sql](../../schema.sql) |
| 主站与管理台 | 各自的 `src/App.tsx`、`pages/`、`components/`、`auth/`、`api/` |
| 播放、歌词和系统集成 | [player](../../Web/src/player)、[desktop](../../Web/src/desktop)、[Rainmeter](../../Rainmeter/README.md) |

## 身份与访问控制

- 支持管理员建号与注册申请审批。邮箱验证码和密码可用于登录。密码修改需验证码，邮箱和用户偏好由 `PATCH /api/me` 更新。认证临时态、限流和令牌吊销由 KV 处理。
- 登录用户可读取 shared、global，游客仅在站点允许时读取 global。private 限所有者和管理员。听众不能上传和自建歌单。检查入口中间件后仍需检查具体条目的权限。
- `internal/api/entry_view.go` 中的 `entryView` 为列表、详情和歌单输出公共字段，与分享页 SEO 共用 `entryMetadata`。历史条目保留独立精简投影。
- 展示时长由 `internal/store/entry_duration.go` 统一选择。歌曲优先主音源，再取其他源音频，最后取转码音频。MV 优先原视频，再取网页视频，最后回退到音轨。同级取最长正值。关联 MV 通过批量查询复用该规则。API 的 `duration_ms` 以毫秒计，未知时返回 `null`。SEO 转为整秒，缺失时省略时长。
- 播放档位白名单、下载开关和条目可见性分别校验。客户端缓存不授予访问权。
- `Web/src/api/client.ts` 负责令牌和刷新，媒体元素 URL 可携带查询令牌。日志、截图和测试记录应移除令牌。社交预览由 `internal/api/seo.go` 生成，检查预览字段与实际文件访问两个层面。

## HTTP 接口与前端

完整路由以 [server.go](../../internal/api/server.go) 的 Handler 注册为准。[OpenAPI](../../openapi.yaml) 用于查询请求及响应结构。新增字段时检查实际序列化、文档以及两个前端中相应的类型。

| 路径前缀 | 职责 |
| --- | --- |
| `/api/health`、`/api/config`、`/api/auth` | 健康、公开配置、验证码、注册、登录和刷新 |
| `/api/media/upload`、`/api/media/uploads`、`/api/media/files` | 直传、断点续传、文件列表 |
| `/api/media/entries` | 预览、创建、批量操作、详情、流、封面、歌词、换源和下载 |
| `/api/lyrics`、`/api/playlists`、`/api/me` | 歌词资源、持久歌单与顺序、个人资料、密码与历史 |
| `/api/users`、`/api/registrations`、`/api/admin` | 用户、审批、设置、统计、审计、任务与维护 |

主站 `/play/:id` 支持分享直达，其他业务页面按路由鉴权。页面发起操作，组件负责展示，`utils/` 放 LRC、音质等可测试逻辑。主题和布局偏好由登录状态与主题模块应用。管理台独立构建，生产路径为 `/admin/`。

主站的 [Vite 配置](../../Web/vite.config.ts) 注册 PWA。导航回退排除 API 与管理台。封面和歌词用 NetworkFirst，媒体流走网络。排查旧版本时先核对当前静态包、Service Worker 和会话数据。

## 两端共享代码与分页

最近核实于 2026-12-24

`Shared/` 只放两端通用的 TypeScript 逻辑，不依赖 React、Ant Design 或任一应用的登录状态。Web 与 Admin 分别安装依赖、编译和部署。Vite 开发服务允许读取同级 Shared 目录，Docker 构建也要复制该目录。部署时仍只分发编译产物。

- [ListRequests](../../Shared/requests.ts) 按列表隔离请求。替换查询使前一个请求失效，即使旧请求最后返回，也不能写入数据、报错或清除新请求的加载标志。失效只影响回调，不中断网络传输。
- [Web 分页](../../Web/src/hooks/usePagedList.ts) 在查询变化时重读第一页，追加成功才推进页码。新增或删除会改变分页偏移，调用 `refresh()` 重新读取。调用方用 `useCallback` 绑定筛选条件。
- [管理台表格](../../Admin/src/hooks/useTablePage.ts) 保留受控页码，刷新时使用最新筛选条件。验证时先拖慢旧查询，再切换筛选，确认最终内容、总数和错误状态只属于新查询。

## 扩展边界

同一业务操作需要同时由 HTTP 请求和后台任务调用时，先提取与请求对象无关的函数，显式传入调用所需的数据和依赖。规则发展到需要独立测试与协调多个存储操作时，再考虑建立单独业务包。保留 `main.go` 作为装配入口，避免让存储和媒体包反向依赖 HTTP 层。
