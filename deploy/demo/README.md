# Linux amd64 演示站部署

只有推送 v 开头的标签且同一次工作流的 release 成功才运行 deploy-demo。main、PR 和 workflow_dispatch 不部署。版本格式为 v 后接 1 至 100 个英文字母、数字、点、下划线或连字符。重跑符合条件的推送任务也可能再次部署。正式发布成功后若部署失败，Release 会保留。

## 一次性安装

适用于已安装受限 SSH 网关的 Ubuntu 主机。服务 mmw-demo.service 当前以 root 运行，工作目录 /opt/MyMusicWebsite-demo，有 MyMusicWebsite、.env、data、Web/dist 和 Admin/dist。需要 systemd、sudo、Python 3.8+。仅支持数据都在 data 内，应用以非特权端口在本机 HTTP 提供 API 和两个前端。若 Caddy 直接从旧目录提供静态文件，应先调整为反代应用，否则本机检查无法发现公网仍在加载旧版。

从可信提交取出整个 deploy/demo 目录，检查脚本再运行。无需复制 GitHub Secrets 或私钥到服务器。先在该目录执行：

```bash
sudo bash install.sh check
```

预检只读取现有配置、服务进程和目录，访问本机健康检查和页面。若失败，先核对路径、端口和版本。**不要跳过预检**。维护窗口内完成一致性备份（数据目录、.env、systemd 单元、旧程序和静态文件），确保旧服务重新启动后再执行：

```bash
sudo bash install.sh apply
systemctl show mmw-demo.service -p User -p Group -p ExecStart
```

apply 仅用于首次安装，会短暂停服。它创建独立运行用户 mmw-demo，将 data 内文件的属主改为该用户，data 目录设为 0700，.env 设为 root:root 0600。原单元继续读取 .env，新增 drop-in 指定非 root 用户和统一版本指针。原目录本身不搬迁。检查 .env 使用标准 systemd EnvironmentFile 语法，应用需要写入的路径应只在 data 下。安装后不再运行旧 SSH 初始化脚本，否则会覆盖新版网关。

首次 current 指向 /opt/MyMusicWebsite-demo。新版本保存在 /var/lib/mmw-demo-deploy/site/，current 与 previous 分别指向当前和上一版。部署账号只可通过 sudo 调用无参数、由 root 持有的 mmw-demo-restart，脚本会校验 systemd 的 User 和 Group。安装成功后从原 SSH 客户端执行 check，应看到 cd=enabled。

## GitHub

在 demo Environment 保存 DEMO_SSH_HOST、DEMO_SSH_PORT、DEMO_SSH_USER（mmw-deploy）、DEMO_SSH_KEY 和 DEMO_KNOWN_HOSTS。最后一项是经过核实的 OpenSSH known_hosts 完整记录，非 22 端口用 [主机]:端口 格式。建议限制环境为 v* 标签，并用仓库规则限制谁能创建和更改这些标签。发布程序具有应用运行用户的数据和配置访问权，应按该权限保护发布密钥和标签。

工作流从同一次构建下载二进制及前端包，校验 SSH 主机，依次执行 check、upload 和 deploy。服务器在锁内核对 SHA-256 及工作流序号，拒绝比已成功部署任务更早的 run number。输入为不超过 256 MiB 的普通 tar，只允许程序和两个 dist 目录。校验和用于检查传输一致性，不替代发布权限控制。

## 失败处理

切换 current 后，重启并核对 API 版本、SQLite、Redis 状态以及主站和管理台实际入口脚本。未配置 Redis 的 degraded 状态可接受。失败时恢复旧链接并重启、检查旧页面，任务仍会报错。公网反代、浏览器 PWA 缓存不在本机验证范围。

**自动回退仅涉及程序和静态资源**。有不兼容数据库迁移的版本，发布前应先备份并安排维护窗口。必要时停服恢复数据库和媒体。暂不自动清理历史目录，请定期检查磁盘，保留 current 和 previous 所指目录。

安装中断时先检查以下信息，不要重复执行 apply 或直接恢复 root 身份运行新包。

```bash
sudo systemctl status mmw-demo.service --no-pager
sudo systemctl show mmw-demo.service -p User -p Group -p DropInPaths
sudo journalctl -u mmw-demo.service -n 50 --no-pager
readlink -f /var/lib/mmw-demo-deploy/site/current
```

若降权后旧程序启动失败，检查 data 目录权限、端口和 .env，再执行 daemon-reload 和 restart。SSH 网关仅在旧版通过验证后才启用部署。原网关备份在 /usr/local/lib/mmw-demo/gate.before。要暂停后续部署可将其恢复至 /usr/local/sbin/mmw-demo-gate（root 所有，0755），并移除 /etc/sudoers.d/mmw-demo-restart。切勿对外粘贴包含访问令牌或邮件验证码的完整日志。

在仓库根目录执行 `python3 -B -m unittest discover -s deploy/demo` 运行无特权测试。
