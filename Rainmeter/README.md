# Rainmeter 桌面歌词插件与皮肤

目录结构：

```
Rainmeter/
  dll/                       Rainmeter 插件（C++，WebSocket 服务端 + 歌词时间轴 + 状态外推）
    MyMusicLyrics.cpp        Rainmeter 导出入口
    BridgeService.h/.cpp     服务生命周期与共享状态
    PlaybackState.cpp        歌词时间轴与播放状态
    WebSocket.cpp            WebSocket 连接与帧处理
    WebSocketHandshake.h     握手处理
    Json.h                   消息解析
    RainmeterAPI.h           Rainmeter 插件 API 的最小声明（Rm* 函数用 GetProcAddress 运行时解析，不需要官方 SDK/导入库）
    CMakeLists.txt
    build.cmd                Windows 一键构建（需要 VS C++ 工具链 + CMake）
  skin/MyMusicLyrics/        示例皮肤（Lyrics.ini）
```

## 一、网页侧设置（仅保存在本地）

打开网页 **设置 → 桌面歌词**：

- **启用桌面歌词**：开关（默认关闭）
- **连接地址**：默认 `ws://127.0.0.1:18765/ws`（本机回环；与皮肤的 `Port` 一致）。
  仅接受本机回环地址，用户填写的内容会原样保存
- **连接密钥**：与皮肤文件里的 `Token` 一致（密钥以皮肤文件为准）

这些设置只写入浏览器 `localStorage`，**不会上传到服务器**。
启用后，网页会把当前播放的歌词与进度发送给本机插件；**不需要停留在播放详情页**——
桥接模块挂在应用根部，切到任何页面（或后台播放）都持续同步。
没有打开网页、没有歌词或没有播放时，皮肤显示占位文字 `rainmeter歌词组件`。

播放结束（单曲播放 / 列表播放停在结尾）时，网页发送 `ended` 状态，皮肤显示占位文字；
切歌加载歌词期间会保留上一首的歌词，新歌词到达或确认不可用后才替换，避免占位闪烁。

网页进入后台后浏览器会节流 JS 定时器，状态消息可能很久才发一次。插件通过 WebSocket ping/pong
判断连接是否真的还在（浏览器网络层自动回 pong，不依赖页面 JS），连接还在时即使状态消息过期
（`ConnectionState = stale`）也保留最后已知的歌词并冻结进度；只有连接断开（15 秒没有任何帧）
才显示占位文字。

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
`Lyrics.ini` 里用注释写全了插件支持的所有字段（`Field`）、选项与用法模板，需要显示歌名 / 歌手 /
播放进度等，取消对应注释并加上 Measure + Meter 即可。

皮肤背景：`[Variables]` 里的 `BackgroundColor`（R,G,B）与 `BackgroundAlpha`（0-255，0 = 完全透明，
默认 120 = 半透明）控制背景颜色与透明度，改完后刷新皮肤生效。

配置来源：皮肤里的 `Token` / `Port` / `AllowedOrigin` 只在带 `Config=1` 的 Measure 上生效（示例皮肤三个
Measure 都有），第一个 Reload 或 `Config=1` 的 Measure 决定全局配置，其它 Measure 不会再覆盖它。

皮肤的 Measure 接口（`Field` 选项，插件都支持，按需在皮肤里加 Measure 即可）：

| Field | 说明 |
| --- | --- |
| `CurrentLyric` | 当前歌词行（未连接/无歌词/无播放/`ended` 时为 `rainmeter歌词组件`；连接仍在但状态 `stale` 时保留最后歌词） |
| `PreviousLyric` / `NextLyric` | 上一句 / 下一句 |
| `Title` / `Artist` / `Album` | 曲目信息 |
| `ConnectionState` | `connected` / `stale`（连接还在、状态超过 15 秒未更新）/ `disconnected` |
| `PlaybackState` | `playing` / `paused` / `ended` / `idle` 等（`ended` 时显示占位文字） |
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

## 故障排查

- **连不上**：确认 Rainmeter 已加载 `MyMusicLyrics` 皮肤（Rainmeter 管理器里能看到），
  再看 Rainmeter 的日志（`%APPDATA%\Rainmeter\Rainmeter.log`）：插件启动时会写入
  `已监听 ws://127.0.0.1:18765/ws`，收到认证请求会写「连接失败：连接密钥不匹配 / 皮肤里没有设置 Token」
  或「网页已连接并认证成功」；端口被占用也会给出失败原因
- **密钥不匹配**：皮肤 `Lyrics.ini` 的 `Token` 与网页「设置 → 桌面歌词 → 连接密钥」必须一致
  （皮肤里默认是 `change-me`，请改成自己的随机串）
- **HTTPS 站点**：Chrome 对 `ws://127.0.0.1` 这类本机回环地址有混合内容豁免，但会走
  「本地网络访问（LNA）」权限提示（Chrome 147 起也覆盖 WebSocket），请允许；还要检查站点自身的
  `Content-Security-Policy` 的 `connect-src` 是否允许 `ws://127.0.0.1:*`。这些限制与 PWA 无关
- 插件把错误分得比较细：端口没监听、Upgrade/Connection 头或路径 `/ws` 不合法、Origin 被拒、
  配对密钥不匹配，都会在 Rainmeter 日志里有不同的提示
- 皮肤的 `Port` 与网页连接地址里的端口必须一致（默认 18765）

## 五、通信协议（与 Web 侧 `Web/src/desktop/bridge.ts` 一致）

- 传输：WebSocket（UTF-8 JSON），网页 → 插件；插件默认监听 `127.0.0.1:18765`
- 握手：`hello {v:1, pairingToken}` → `welcome {sessionId}`
- 快照：`snapshot {seq, trackEpoch, track{id,title,artist,album}, lyrics{revision,status,lines[{atMs,texts[]}]}, playback{state,positionMs,durationMs,rate}}`
- 校准：`state {seq, trackEpoch, trackId, playback, reason}`（网页约 500ms 一次；暂停/切歌/跳转立即发送）
- 播放状态：`playback.state` 为 `playing` / `paused` / `ended` / `idle`。`ended` 表示单曲播放或列表播到末尾后停住，
  插件把它当作不可用并显示占位文字；切歌加载歌词时 `snapshot.lyrics.status = loading` 仍带上一首的时间轴，
  到达新歌词（`ready`）或确认不可用（`unavailable`）后才替换或清空
- 连接存活：插件约每 5 秒发 WebSocket ping，浏览器自动回 pong；15 秒没收到任何帧（含 pong）就关闭会话。
  连接仍在但 15 秒没有状态消息时记为 `stale`，保留最后歌词；断开后显示占位文字
- 插件按本机单调时钟外推播放位置，二分查找当前歌词；播放状态过期后冻结位置
