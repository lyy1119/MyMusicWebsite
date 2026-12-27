# 播放器与桌面扩展

[开发指南](../../DEVELOPMENT.md) · [源码组织与维护](../development/coding-standards.md)

## 从播放意图到状态更新

```mermaid
flowchart TD
  UI["媒体库、歌单、历史、详情"] --> Play["playTrack"]
  Next["系统上下首、自动切歌、会话恢复"] --> Play
  Play --> Item["toQueueItem"]
  Item --> Check{"有可用的 PlayerTrack？"}
  Check -->|有| Start["startTrack"]
  Check -->|缺失| Detail["补查详情并映射"]
  Detail -->|请求仍有效| Start
  Start --> Audio["活动媒体元素与增益"]
  Start --> Session["Media Session 元数据"]
  Audio --> Events["媒体事件"]
  Events --> State["状态快照和订阅"]
  State --> View["页面与桌面歌词"]
  Events --> History["进度上报与会话保存"]
```

从 [index.ts](../../Web/src/player/index.ts) 导入公开能力。常驻的 audio 和 video 由播放器拥有，React 页面只认领显示区域。不要在页面里重新创建媒体源或手写一个仅含 ID、标题、时长的播放对象。

| 模块（均在 Web/src/player） | 修改入口 |
| --- | --- |
| player.ts | 统一起播、恢复、暂停、停止、上下首和队列操作的协调 |
| types.ts、metadata.ts | 快照与音频参数类型、API 摘要到 PlayerTrack 的唯一映射、增益校验 |
| queue.ts、playback.ts | 队列创建与移除策略、随机下标、默认档位、菜单及流地址 |
| usePlaybackRoute.ts、intent.ts | 页面交互、显式播放意图、切歌从头播放标记 |
| media.ts、mediaEvents.ts | 媒体元素、真实时钟、seek、加载完成、播放结束与错误 |
| audioGraph.ts、controls.ts | Web Audio 节点复用、用户音量、音质和循环方式 |
| state.ts、hooks.ts | 快照、订阅、切歌通知、useSyncExternalStore 与视频容器认领 |
| video.ts、mediaSession.ts | 视频容器、全屏、系统元数据、进度和按键回调 |
| history.ts、persistence.ts、preferences.ts | 进度上报、标签页恢复、音量与播放模式偏好 |

## HLS 与回退

最近核实于 2026-12-26

[delivery.ts](../../Web/src/player/delivery.ts) 负责为常驻媒体元素选择传输方式。起播、恢复和切档复用同一个入口。[metadata.ts](../../Web/src/player/metadata.ts) 在条目明确返回 `hls_enabled: false` 时省略播放队列中的清单映射，编辑页仍保留关联状态。旧服务端未提供该字段时沿用 HLS 优先。存在对应版本且支持 MSE 时由 hls.js 请求清单和字节区间，只给预期 API 地址附加认证头。前向缓冲目标 18 秒，按整片读取，实际值可能超过目标。后向保留目标 12 秒。PWA 不缓存清单和音视频内容。

没有清单或环境不支持时直接走 Range。站点关闭 HLS 后，旧队列发起的新清单请求会得到不可缓存的 404，触发原有回退。已经取得清单的会话仍可按原权限读分片。重新启用后，旧的 Stream 队列需重新加载条目才能恢复 HLS。致命错误时销毁当前会话，沿用位置和播放意图回退。切歌后忽略旧会话的迟到错误。回退仍受[播放档位与权限](audio-quality.md)约束。

## 调用与状态约定

- 列表已带摘要时，`toPlayQueue` 与追加操作都调用 `toQueueItem`。队列只缓存播放字段。完整数据同步起播，避免在用户点击与 play 之间插入网络等待。MV 可先通过 `requestPlayIntent` 导航，浏览器前进后退不能无条件抢播。
- 历史摘要和旧会话可能缺少 track 或 gain。缺失时查询详情，递增请求序号使过期响应失效。新曲、暂停、停止和切换账号后，旧请求不得再起播。有效的恢复快照先加载再后台校验。详情页拿到当前曲目时用 `refreshCurrentTrack` 更新参数，无需重载媒体。
- 默认档位优先用户偏好，否则从可用且获准的档位中选择。切换音质保留时间与暂停状态。只有活动元素的事件可写状态，另一元素需停播并清除 src。
- 初始化时注入系统控制回调。切歌先写 Media Session 元数据，再设置 src，加载和播放事件再次同步。队列长度决定上下首按键。系统 stop 回到开头并保留队列，站内 stop 清队列。
- 单曲播放、顺序播放、列表循环、随机播放、单曲循环分别测试列表边界。切歌前上报旧曲完成，队列切歌从零开始。历史按用户和条目 UPSERT，页面隐藏时补报。切换账号的清理不能把旧历史写给新用户。
- `sessionStorage` 的 `pmusic_playback_session_v1` 保存当前媒体、队列、下标、模式、音质、进度及播放状态。恢复时保留暂停语义。持久歌单由服务端管理。

## 音频处理

```mermaid
flowchart LR
  El["活动 audio / video"] --> Source["MediaElementSource"]
  Source --> Gain["GainNode"]
  Gain --> Output["destination"]
  Param["曲目 gain"] --> Gain
  Vol["用户音量"] --> El
```

[音频图](../../Web/src/player/audioGraph.ts) 按媒体元素复用节点。无法建立音频图时保留原始播放。服务端如何计算增益见[响度平衡](media.md#响度平衡)。

### 增加一个音频参数

1. 在 API 输出与 `MediaEntrySummary` 描述来源，明确缺失值及合法范围。需要新存储时一并处理迁移。
2. 在 `AudioProcessingParams` 中声明归一化后的必填字段。在 `metadata.ts` 唯一构造点赋值。旧缓存不会由 TypeScript 自动升级，请同步更新缓存有效性判断和兼容测试。
3. 在 `audioGraph.ts` 应用参数。每个媒体元素只创建一次 MediaElementSource，复用 AudioContext 与节点。用户音量由媒体元素维护，避免二次放大。
4. 验证列表直接起播、追加、切歌、移除当前项、MV、旧会话与恢复。通过实际节点或输出振幅检查效果。只看媒体元素 volume 无法确认增益。

**扩展示例。** 如果将来加入 EQ，可在音频图内部组合滤波节点，单独处理参数更新、旁路与释放。先确定参数属于曲目还是用户，再决定从媒体摘要或用户偏好读取。验证关闭效果后恢复原有输出，切歌、切 MV 和反复开关时不重复连接节点。

## 歌词和桌面扩展

最近核实于 2026-12-27

`utils/lrc.ts` 排序后合并时间戳完全相同的歌词，忽略无时间戳续行。`LyricsPanel` 用 requestAnimationFrame 读取 `getCurrentTime()`，只在歌词索引变化时更新高亮。进度条可用 timeupdate。保留拖动预览和短句快速切换。

`desktop/bridge.ts` 订阅 getSnapshot、subscribe、subscribeTrackChange 和真实时钟，自行加载歌词并发送快照、状态和心跳。网页本地设置与皮肤 Token 配对，默认连接 `ws://127.0.0.1:18765/ws`。DLL 在 Reload 读取配置后监听，使用单调时钟外推位置；状态消息过期（stale）时冻结位置并保留最后已知的歌词，连接断开后才显示占位文字。检查端口、允许来源、密钥、认证与重连，区分连接存活和状态新鲜度。详见 [Rainmeter 指南](../../Rainmeter/README.md)。

播放结束的状态与歌词保留规则：

- 播放器的快照带 `ended` 标记：只有单曲播放、列表播放播到最后一首这类停在结尾的情况置真，开始播放、拖动进度、停止或切换曲目时复位。桥接据此发送 `playback.state = 'ended'`（替代原来的 `paused` + 位置 0），插件把 `ended` 当作不可用，本句显示占位文字，不再按 0 秒位置匹配第一句歌词。
- 切歌加载歌词期间，桥接不清空已加载的歌词，`snapshot.lyrics.status` 为 `loading` 时继续带上一首的时间轴；新歌词到达（`ready`）或确认不可用（`unavailable`）后才替换或清空，避免占位闪烁。没有新歌词时最终仍显示占位。
- 皮肤 Measure 读取的 `PlaybackState` 会返回 `ended`；插件在 `ended` 时清空上一句/下一句与本句的匹配结果。网页定时发送的 `state` 消息仍每 500ms 到达，插件的新鲜度判定不受影响。
- 连接存活由插件主动发送 WebSocket ping 帧并等待浏览器自动回复的 pong 判定（约 5 秒一次；浏览器网络层回复，不受页面 JS 定时器节流影响）。超过 15 秒没有收到任何帧（含 pong）才断开会话；因此连接真正断开时插件能较快显示占位文字，而后台标签页被节流、暂时收不到 `state` 时不会误判。
- 插件区分连接存活与状态新鲜度：`ConnectionState` 为 `connected`（15 秒内有状态消息）、`stale`（连接仍在、状态消息超过 15 秒未更新）或 `disconnected`。`stale` 时继续显示最后已知的歌词并冻结进度、标题等信息；只有 `disconnected`、没有歌词、没有曲目或 `ended` 时才显示占位文字。

## 播放页与插件源码

最近核实于 2026-12-24

[播放页](../../Web/src/pages/PlayPage.tsx) 负责组合界面与绑定操作。修改进入页面时的续播和换曲导航看 [usePlaybackRoute](../../Web/src/hooks/usePlaybackRoute.ts)，修改歌词加载和切歌取消看 [usePlayLyrics](../../Web/src/hooks/usePlayLyrics.ts)，修改布局与全屏看 [usePlayLayout](../../Web/src/hooks/usePlayLayout.ts)。媒体库点击播放时使用 [usePlayEntry](../../Web/src/player/usePlayEntry.ts)。页面统一从 `player/index.ts` 调用 `usePlayEntry`、`toPlayQueue` 等公开能力。播放器包内直接引用实现模块，纯队列测试从 `player/queue.ts` 导入，避免初始化浏览器媒体元素。

Rainmeter 的导出函数留在 `MyMusicLyrics.cpp`，连接生命周期由 `BridgeService.cpp` 管理，帧收发与握手见 `WebSocket.cpp` 和 `WebSocketHandshake.h`，歌词状态与时间外推见 `PlaybackState.cpp`。构建时使用 [CMake 工程](../../Rainmeter/dll/CMakeLists.txt) 编译所有源文件。
