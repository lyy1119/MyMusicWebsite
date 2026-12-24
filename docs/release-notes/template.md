## 使用方式

### Docker（推荐）

```bash
docker pull ghcr.io/lyy1119/mymusicwebsite:{{VERSION}}
docker pull ghcr.io/lyy1119/mymusicwebsite:latest
```

```yaml
services:
  app:
    image: ghcr.io/lyy1119/mymusicwebsite:{{VERSION}}
    ports: ["8080:8080"]
    volumes: ["/srv/mmw:/data"]
    environment:
      JWT_SECRET: 换成随机字符串
```

镜像内置 ffmpeg，支持 linux/amd64 与 linux/arm64。

### 二进制

请将同版本的**程序包和前端包**解压到同一目录。以下以 amd64 为例，arm64 设备将程序包名中的 `amd64` 换成 `arm64`。

| 系统 | 程序包 | 前端包 |
| --- | --- | --- |
| Linux | `MyMusicWebsite-{{VERSION}}-linux-amd64.tar.gz` | `mymusicwebsite-web-{{VERSION}}.tar.gz` |
| Windows | `MyMusicWebsite-{{VERSION}}-windows-amd64.zip` | `mymusicwebsite-web-{{VERSION}}.zip` |

Linux 程序包保留执行权限。Windows 解压后运行对应的 `.exe`。

解压后目录结构（二进制与两个 dist 目录同级）：

```
你的目录/
├── MyMusicWebsite-{{VERSION}}-linux-amd64
├── Web/dist/...
└── Admin/dist/...
```

然后在**该目录**执行 `./MyMusicWebsite-{{VERSION}}-linux-amd64`。
程序按「当前工作目录」查找前端（`WEB_DIST` / `ADMIN_DIST` 可覆盖）。

```bash
tar -xzf MyMusicWebsite-{{VERSION}}-linux-amd64.tar.gz
tar -xzf mymusicwebsite-web-{{VERSION}}.tar.gz
JWT_SECRET=$(openssl rand -hex 32) DEV_MODE=false ./MyMusicWebsite-{{VERSION}}-linux-amd64
```

校验和见 `SHA256SUMS.txt`。

### Rainmeter 桌面歌词（Windows）

`MyMusicWebsite-rainmeter-{{VERSION}}.zip` 包含插件 `MyMusicLyrics.dll` 与皮肤
`Skins/MyMusicLyrics`（另有 README）：

1. `MyMusicLyrics.dll` 放到 Rainmeter 的 Plugins 目录（默认 `%APPDATA%\Rainmeter\Plugins`）
2. `Skins/MyMusicLyrics` 放到 Rainmeter 的 Skins 目录（默认 `%APPDATA%\Rainmeter\Skins`）
另外提供 `MyMusicWebsite-rainmeter-{{VERSION}}.rmskin`：双击即可由 Rainmeter
的 Skin Installer 自动安装（皮肤 + 插件 DLL），装好后编辑皮肤 `Lyrics.ini` 的 `Token` 与 `Port`。

3. 编辑皮肤 `Lyrics.ini` 的 `Token`（连接密钥）与 `Port`（默认 18765）
4. 网页「设置 → 桌面歌词」启用并填入同一串连接密钥（设置只保存在本地）

### 离线导入镜像

附件里的 `mymusicwebsite-{{VERSION}}-amd64.tar.gz` 是 amd64 单架构镜像，
没有 GHCR 访问条件时可以直接：

```bash
docker load -i mymusicwebsite-{{VERSION}}-amd64.tar.gz
docker run -d -p 8080:8080 -v /srv/mmw:/data \
  -e JWT_SECRET="$(openssl rand -hex 32)" \
  ghcr.io/lyy1119/mymusicwebsite:{{VERSION}}
```
