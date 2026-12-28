# 发布与 Demo 部署

[开发指南](../../DEVELOPMENT.md) · [构建工作流](../../.github/workflows/build.yml) · [服务器安装与恢复](../../deploy/demo/README.md)

## 从提交到发布

```mermaid
flowchart TD
  Main["推送 main 或手动构建分支"] --> Check["检查来源"]
  Tag["推送 v* 标签"] --> Anc{"标签提交已进入 main 历史？"}
  Anc -->|否| Stop["终止"]
  Anc -->|是| Check
  Check --> Tests["Go 与 Web 测试"]
  Check --> Rain["Rainmeter DLL 与皮肤"]
  Tests --> Bin["多平台二进制"]
  Tests --> Web["Web 与 Admin 静态包"]
  Web --> Docker["组装 Docker 镜像"]
  Bin --> Docker
  Docker --> Publish{"发布标签构建？"}
  Publish -->|否| Artifact["保留构建产物"]
  Publish -->|是| Registry["推送多架构镜像到 GHCR"]
  Registry --> Release["创建 GitHub Release"]
  Rain -->|普通构建| Artifact
  Rain -->|标签构建| Release
  Notes["版本日志与通用模板"] --> Release
  Release -->|发布成功| Demo["部署 Demo"]
```

Git 标签指向提交。`check-ref` 对标签执行祖先检查，允许 `main` 当前提交和已合入的历史提交。其他提交的标签仍可能产生一条工作流记录。检查依赖标签所指提交内的工作流，旧提交可能沿用旧规则。手动选择标签执行不会进入这条发布路径。

普通分支构建使用分支名和短提交号，标签构建使用完整标签。Go 在编译时写入版本，Web 通过 `VITE_APP_VERSION` 写入静态资源。CI 镜像复用上游产物。排查更新时对照登录页或「我的」页脚与 `/api/health`，两者不一致时检查反代静态目录和 PWA 缓存。

发布前按[版本日志步骤](../../DEVELOPMENT.md#发布前编写版本日志)核对文档。发布任务从标签提交取出日志及模板，生成说明，上传附件和校验和。日志缺失可继续，模板必须存在。

Release 任务单独打包 amd64 和 arm64 程序。Linux 先设为 `0755` 再归档为 `.tar.gz`，Windows 将 `.exe` 打包为 `.zip`。`SHA256SUMS.txt` 校验的是发布附件。Docker 和 Demo 直接下载原始 Actions 产物，独立于 Release 附件格式。

## Demo 切换与恢复

```mermaid
flowchart TD
  A["下载同次构建的 Linux amd64 与前端包"] --> B["受限 SSH 上传"]
  B --> C["加锁、校验摘要、检查归档并解包"]
  C --> D["保存 previous 并切换 current"]
  D --> E["重启 mmw-demo.service"]
  E --> F{"重启和本机验证成功？"}
  F -->|是| G["记录成功的运行序号"]
  F -->|否| H["恢复旧链接、重启并复验"]
  H --> I["报告部署失败"]
```

| 边界 | 约定 |
| --- | --- |
| 发布用户 `mmw-deploy` | 写入 `/var/lib/mmw-demo-deploy/` 下的 `incoming` 和 `site`，通过固定辅助命令重启服务 |
| 运行用户 `mmw-demo` | 从 `site/current/MyMusicWebsite` 启动，工作目录为 `/opt/MyMusicWebsite-demo`，数据写入该目录的 `data/` |
| systemd | 保留原 `.env`，追加 `/etc/mmw-demo-paths.env` 覆盖 `WEB_DIST` 和 `ADMIN_DIST`，两个前端跟随 `current` 切换 |

首次安装后 `current` 指向原部署目录。后续发布使用独立版本目录。清理时保留当前和上一版本以及原工作目录。

本机验证检查 API 版本、SQLite、Redis 状态和两个前端入口脚本。公网代理与浏览器缓存需要单独验证。**回滚只恢复程序和静态文件**。涉及不兼容迁移时，先准备一致的数据备份与恢复步骤。Demo 部署失败不会撤销已经发布的 Release。

## 构建产物清理

Actions 按构建批次保留最近 3 次产物（含本次），分支和标签 共用名额。单份产物最长保留 14 天，Release 附件不受影响。 `cleanup.yml` 在构建开始和结束时分别检查，按启动时间排序，仅清理 `build.yml` 和已合并到其中的旧 `rainmeter.yml` 的已结束批次。并行构建期间可能暂时超过 3 批。
