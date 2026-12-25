# MyMusicWebsite 开发指南

部署、备份和首次登录见 [README](README.md)。本文说明当前实现及扩展时需要维持的行为。变更历史放在 [release notes](docs/release-notes/)。

## 项目地图

主站和管理台独立编译，共用一个 Go 服务。构建任一前端时都需保留同级的 [Shared](Shared/) 源码目录。服务端负责身份、数据与媒体处理，浏览器负责播放、音效和界面。桌面歌词通过本机连接工作。

```mermaid
flowchart TD
  Web["Web 主站 / PWA"] -->|HTTP 与 Range| Go["Go 服务"]
  Admin["Admin 管理台"] -->|HTTP| Go
  Web -->|本机 WebSocket| DLL["Rainmeter DLL"] --> Skin["歌词皮肤"]
  Go --> DB["SQLite 元数据"]
  Go --> Files["媒体目录"]
  Go --> KV["Redis 或进程内 KV"]
  Go --> Media["FFmpeg / FFprobe"]
  Go --> SMTP["SMTP（可选）"]
```

| 开发任务 | 先读 |
| --- | --- |
| 查路由、会话、共享分页、PWA 缓存或前后端边界 | [系统架构与源码索引](docs/architecture/overview.md) |
| 改音质档位、逐档转码、HLS 封装、播放预读限速或下载选档 | [音质判定、播放与下载](docs/architecture/audio-quality.md) |
| 改上传、封面替换、响度、索引迁移或排查代理问题 | [媒体数据与处理](docs/architecture/media.md) |
| 改队列、音效、系统控制或歌词 | [播放器与桌面扩展](docs/architecture/player.md) |
| 改构建、发布、Demo 部署或回滚 | [发布与部署](docs/architecture/deployment.md) |
| 决定是否抽象、拆分或引入依赖 | [设计原则](docs/development/principles.md) |
| 安排文件、验证改动、准备提交 | [源码组织与维护](docs/development/coding-standards.md) · [Agent 指南](AGENTS.md) |

## 开发约定

- 先找业务规则的维护位置和全部调用入口。播放统一经 `Web/src/player/index.ts`，文件删除遵守引用计数与回收流程。
- 按变化原因拆分模块。页面表达操作意图，业务模块处理规则，数据访问层维护事务。新抽象应解决具体的重复或耦合问题。
- 接口变化要核对权限、序列化、前端类型和旧客户端。持久化变化要验证升级、重启和回滚边界。
- 修复缺陷时补上能复现原问题的测试。同步修改对应专题，保持本页作为导航和操作入口。实现细节按功能分节，每节标注最近核实日期（YYYY-MM-DD），只更新本次核对的部分。

## 从源码运行

按照 [go.mod](go.mod) 使用 Go 1.27，前端使用与 CI 一致的 Node.js 22 和 npm。准备 FFmpeg、FFprobe。两个前端各有锁文件，分别安装。以下命令均从仓库根目录开始。

```sh
cp .env.example .env    # 已有本地配置时跳过，填入 JWT_SECRET 和开发环境的邮件配置
go mod download
go run .
```

在另外两个终端按需启动前端。

```sh
(cd Web && npm ci && npm run dev)     # http://localhost:5173
(cd Admin && npm ci && npm run dev)   # http://localhost:5174
```

开发服务器将 /api 代理到 127.0.0.1:8080。也可在两个前端分别执行 `npm run build`，由 Go 一并提供静态资源。访问 `/api/health` 核对运行版本。未配置 Redis 时使用进程内 KV，未配置完整 SMTP 时在开发日志中查看验证码。请用独立的开发数据库和媒体目录。

## 验证与发布

```sh
go vet ./...
go test ./... -count=1
(cd Web && npm ci && npm test && npm run build)
(cd Admin && npm ci && npm run build)
```

Go 接口测试使用临时 SQLite、内存 KV 和真实路由。Web 构建包含 Hooks 检查、TypeScript 和 Vite。播放器测试见 [playback.test.ts](Web/src/player/__tests__/playback.test.ts)，使用媒体元素替身验证调度。浏览器与操作系统行为还需独立验收。

- 用同一测试音频配置两个不同 gain，固定用户音量，从媒体库、歌单及历史连续切换。检查实际输出、专辑和允许的档位。模拟慢请求后切歌或退出账号。
- 切换播放页和小窗，检查全屏、拖动、暂停切档、刷新恢复、短行歌词。Windows 分别测试浏览器与已安装 PWA 的系统面板、媒体键和 Rainmeter 重连。
- 改接口时同步相关类型、OpenAPI 和测试。改部署或用户操作时更新 README，架构变化更新对应专题和本页索引。Go 使用 gofmt。

[build.yml](.github/workflows/build.yml) 监听 main 推送、v* 标签和手动执行。当前没有 pull_request 触发器。普通 main 构建可下载二进制、双前端静态包、Rainmeter 和镜像归档。发布标签流程推送多架构 GHCR 镜像并生成 Release。Rainmeter 在 Windows 上分别生成 x86、x64 DLL，发布 ZIP 和 RMSKIN。

### 发布前编写版本日志

1. 确定版本号，在 [docs/release-notes/](docs/release-notes/) 下新增与标签同名的 Markdown 文件，保留前缀 `v`。例如，标签 `v1.1.1` 对应 [v1.1.1.md](docs/release-notes/v1.1.1.md)。
2. 标题写成 `# MyMusicWebsite <标签名>`，按需列出功能、改动、修复和测试。涉及配置变更或数据迁移时，写清升级步骤。通用安装说明统一维护在 [template.md](docs/release-notes/template.md) 中。
3. 将版本日志随代码合入 `main`，确认目标提交包含该文件后再打标签并推送。CI 从标签指向的提交读取文档。

Release 正文依次包含版本日志、通用使用说明和 GitHub 自动生成的变更记录。CI 会把模板中的 `{{VERSION}}` 替换为完整标签名。如果版本日志缺失、为空或只有空白字符，CI 会发出警告并继续发布，正文从通用使用说明开始。

## 已知边界

TOTP、自定义主题上传、定向分享码和接收型歌单仍有预留结构。站点没有完整离线曲库。不要从预留表或旧版本说明推断功能已开放。
