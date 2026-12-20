# Rainmeter 桌面歌词插件与皮肤

目录结构：

```
Rainmeter/
  dll/                       Rainmeter 插件（C++，WebSocket 服务端 + 歌词时间轴 + 状态外推）
    MyMusicLyrics.cpp
    RainmeterAPI.h           Rainmeter 插件 API 的最小声明（Rm* 函数用 GetProcAddress 运行时解析，不需要官方 SDK/导入库）
    CMakeLists.txt
    build.cmd                Windows 一键构建（需要 VS C++ 工具链 + CMake）
  skin/MyMusicLyrics/        示例皮肤（Lyrics.ini）
```

## 一、网页侧设置（仅保存在本地）

打开网页 **设置 → 桌面歌词**：

- **启用桌面歌词**：开关（默认关闭）
- **连接地址**：默认 `wss://127.0.0.1:18766/ws`（HTTPS 站点用；皮肤会启动本机 TLS 代理
  `MyMusicLyricsTlsProxy.exe`，由它终止 TLS 后转发到插件的 `ws://127.0.0.1:18765`）；
  用 http 访问站点时也可以填 `ws://127.0.0.1:18765/ws`
- **连接密钥**：与皮肤文件里的 `Token` 一致（密钥以皮肤文件为准）

这些设置只写入浏览器 `localStorage`，**不会上传到服务器**。
启用后，网页会把当前播放的歌词与进度发送给本机插件；**不需要停留在播放详情页**——
桥接模块挂在应用根部，切到任何页面（或后台播放）都持续同步。
没有打开网页、没有歌词或没有播放时，皮肤显示占位文字 `rainmeter歌词组件`。

## 二、皮肤配置（连接密钥保存在皮肤文件里）

编辑 `skin/MyMusicLyrics/Lyrics.ini` 的 `[Variables]`：

```ini
[Variables]
Token=change-me          ; 连接密钥：改成你自己的随机串，网页里填同一串
Port=18765               ; 插件监听端口，网页连接地址为 ws://127.0.0.1:18765/ws
AllowedOrigin=           ; 可选：允许连接的网页来源（逗号分隔，如 https://music.example.com）
```

示例皮肤只显示「上一句 / 本句 / 下一句」三行（`Lyrics.ini`），没有内容时为空字符串；
没有连接 / 没有歌词 / 没有播放时，本句显示占位文字 `rainmeter歌词组件`。

皮肤的 Measure 接口（`Field` 选项，插件都支持，按需在皮肤里加 Measure 即可）：

| Field | 说明 |
| --- | --- |
| `CurrentLyric` | 当前歌词行（无连接/无歌词时为 `rainmeter歌词组件`） |
| `PreviousLyric` / `NextLyric` | 上一句 / 下一句 |
| `Title` / `Artist` / `Album` | 曲目信息 |
| `ConnectionState` | `connected` / `stale` / `disconnected` |
| `PlaybackState` | `playing` / `paused` / `idle` 等 |
| `PositionMs` / `DurationMs` | 播放位置 / 时长（毫秒） |
| `HasLyrics` | 1 / 0 |
| `CurrentLineIndex` | 当前歌词行索引（未匹配时 -1） |

## 三、构建（Windows）

需要 Visual Studio 2019/2022（含 C++ 工具链）与 CMake：

```cmd
cd Rainmeter\dll
build.cmd
```

或手动：

```cmd
cmake -S Rainmeter\dll -B build-dll -A x64
cmake --build build-dll --config Release
```

产物：`build-dll\Release\MyMusicLyrics.dll`（x64；请与 Rainmeter 进程架构一致；
需要 32 位 Rainmeter 时用 `cmake -A Win32` 再配一次并编译）。

CI：主工作流 `.github/workflows/build.yml` 的 `rainmeter` 任务在 `windows-latest` 上编译打包：
- 每次推送都会上传工作流产物 `MyMusicWebsite-rainmeter-<版本>.zip`
  （含 `MyMusicLyrics.dll`、`Skins/MyMusicLyrics`、`README.md`）
- 同时用开源工具 [rmskin-action](https://github.com/2bndy5/rmskin-action) 把 DLL 与皮肤打成
  合法的 `.rmskin` 安装包 `MyMusicWebsite-rainmeter-<版本>.rmskin`（双击即可由 Rainmeter 的
  Skin Installer 安装；包配置见 `RMSKIN.ini`）。rmskin 里同时包含 32/64 位插件
  （`Plugins/32bit/MyMusicLyrics.dll`、`Plugins/64bit/MyMusicLyrics.dll`），与皮肤的安装位置一致；
  CI 按 rmskin-action 要求以 `Plugins/<插件名>/<32bit|64bit>/<dll>` 组织输入目录
- 打 tag（`v*`）时，zip 与 .rmskin 都会随二进制 / 前端包 / 离线镜像一起挂到对应的 GitHub Release

## 四、安装

1. 把 `MyMusicLyrics.dll` 复制到 Rainmeter 的 Plugins 目录（默认 `%APPDATA%\Rainmeter\Plugins`）。
2. 把 `skin/MyMusicLyrics` 整个文件夹复制到 Rainmeter 的 Skins 目录（默认 `%APPDATA%\Rainmeter\Skins`）。
3. 在 `Lyrics.ini` 里把 `Token` 改成你的连接密钥。
4. Rainmeter 管理器中「刷新全部」，加载 `MyMusicLyrics\Lyrics.ini`。
5. 网页「设置 → 桌面歌词」里启用并填入同一串连接密钥。

## HTTPS 站点（wss）

部分浏览器不允许 HTTPS 页面连接 `ws://127.0.0.1`。为此皮肤 `@Resources` 里带了一个小工具
`MyMusicLyricsTlsProxy.exe`（源码 `cmd/lyricstls`，Go 标准库实现）：

- 插件加载时自动启动它（皮肤选项 `ProxyExe=#@#MyMusicLyricsTlsProxy.exe`、`TlsPort=18766`）
- 首次运行会在 `%APPDATA%\Rainmeter\MyMusicLyrics\` 生成自签名证书
  （SAN: `127.0.0.1` / `::1` / `localhost`，有效期 10 年），并执行
  `certutil -user -addstore Root` 把它加入**当前用户**的受信任根证书（无需管理员）
- 之后在网页里把连接地址填成 `wss://127.0.0.1:18766/ws` 即可（网页默认就是这个地址，
  旧版本的 `ws://127.0.0.1:18765/ws` 会自动升级）
- 证书也导出到了 `%APPDATA%\Rainmeter\MyMusicLyrics\MyMusicLyrics.cer`；
  若自动信任失败，可双击它 → 安装证书 → 受信任的根证书颁发机构
- 日志：`%APPDATA%\Rainmeter\MyMusicLyrics\tls-proxy.log`

## 故障排查

- **连不上**：确认 Rainmeter 已加载 `MyMusicLyrics` 皮肤（Rainmeter 管理器里能看到），
  再看 Rainmeter 的日志（`%APPDATA%\Rainmeter\Rainmeter.log`）：插件启动时会写入
  `已监听 ws://127.0.0.1:18765/ws`，收到认证请求会写「连接失败：连接密钥不匹配 / 皮肤里没有设置 Token」
  或「网页已连接并认证成功」；端口被占用也会给出失败原因
- **密钥不匹配**：皮肤 `Lyrics.ini` 的 `Token` 与网页「设置 → 桌面歌词 → 连接密钥」必须一致
  （皮肤里默认是 `change-me`，请改成自己的随机串）
- **HTTPS 站点**：页面是 `https://` 时浏览器可能拦截 `ws://127.0.0.1` 的本地连接
  （Chrome 本地网络访问权限提示）；此时可改用 `http://` 访问，或在浏览器提示时允许本地网络访问
- 皮肤的 `Port` 与网页连接地址里的端口必须一致（默认 18765）

## 五、通信协议（与 Web 侧 `Web/src/desktop/bridge.ts` 一致）

- 传输：WebSocket（UTF-8 JSON），网页 → 插件；插件默认监听 `127.0.0.1:18765`
- 握手：`hello {v:1, pairingToken}` → `welcome {sessionId}`
- 快照：`snapshot {seq, trackEpoch, track{id,title,artist,album}, lyrics{revision,status,lines[{atMs,texts[]}]}, playback{state,positionMs,durationMs,rate}}`
- 校准：`state {seq, trackEpoch, trackId, playback, reason}`（网页约 500ms 一次；暂停/切歌/跳转立即发送）
- 插件按本机单调时钟外推播放位置，二分查找当前歌词；15 秒无更新视为失联（`stale`）
