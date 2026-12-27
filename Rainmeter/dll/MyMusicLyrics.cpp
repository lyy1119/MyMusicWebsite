// MyMusicLyrics：Rainmeter 桌面歌词插件（WebSocket 服务端 + 播放状态缓存 + 歌词时间轴）
//
// 协议与 Rainmeter/skin/MyMusicLyrics/Lyrics.ini、Web 侧 Web/src/desktop/bridge.ts 一致：
//   Web 先连 ws://127.0.0.1:<Port>/ws 并发送 hello（pairingToken 与皮肤的 Token 一致）
//   插件回 welcome（sessionId），之后接收 snapshot（曲目+完整歌词时间轴+播放位置）
//   和 state（高频播放位置校准）。插件按本机单调时钟外推位置并二分查找当前歌词。
//
// 导出函数即 Rainmeter 插件标准 Measure 接口，Field 选项决定输出哪个字段。

#include "BridgeService.h"
#include "RainmeterAPI.h"

#pragma comment(lib, "ws2_32.lib")

using namespace lyrics;

namespace {
BridgeService g_service;
std::mutex g_refMutex;
int g_refCount = 0;

struct Measure {
  void* rm = nullptr;
  std::wstring field;
  std::wstring value;
  double number = 0;
};

}  // namespace

/* ------------------------------ Rainmeter 导出函数 ------------------------------ */

PLUGIN_EXPORT void Initialize(void** data, void* rm) {
  Measure* measure = new Measure();
  measure->rm = rm;
  *data = measure;
  {
    std::lock_guard<std::mutex> lock(g_refMutex);
    g_refCount += 1;
  }
  // 保证 winsock 已初始化；监听服务在 Reload 读到配置之后再启动
  static bool wsaReady = false;
  if (!wsaReady) {
    WSADATA wsa;
    if (WSAStartup(MAKEWORD(2, 2), &wsa) == 0) wsaReady = true;
  }
}

PLUGIN_EXPORT void Reload(void* data, void* rm, double* maxValue) {
  (void)maxValue;
  Measure* measure = (Measure*)data;
  if (!measure) return;
  // 皮肤选项：Field / Token / Port / AllowedOrigin
  // 注意：RmReadString 返回的指针由 Rainmeter 持有，会被后续的 Rm* 调用覆盖，
  // 必须立刻拷贝到自己的字符串里（否则 Token 可能被后面的 AllowedOrigin/Port 读取冲掉）
  measure->field = rmapi::ReadString(rm, L"Field", L"CurrentLyric");
  std::wstring tokenW = rmapi::ReadString(rm, L"Token", L"");
  std::wstring originW = rmapi::ReadString(rm, L"AllowedOrigin", L"");
  int port = rmapi::ReadInt(rm, L"Port", 18765);

  auto toUtf8 = [](const std::wstring& text) -> std::string {
    if (text.empty()) return std::string();
    int size = WideCharToMultiByte(CP_UTF8, 0, text.c_str(), -1, nullptr, 0, nullptr, nullptr);
    if (size <= 0) return std::string();
    std::string out((size_t)size - 1, '\0');
    WideCharToMultiByte(CP_UTF8, 0, text.c_str(), -1, &out[0], size, nullptr, nullptr);
    return out;
  };
  g_service.SetLogTarget(rm);
  if (!rmapi::ApiAvailable()) {
    OutputDebugStringW(L"MyMusicLyrics: 未能在 Rainmeter.dll 中解析 RmReadString（配置可能读取失败）");
  }
  int wsPort = port > 0 && port < 65536 ? port : 18765;
  // Config=1 的 Measure 是配置来源；没有这个选项时按「第一个 Reload」决定
  const bool owner = rmapi::ReadInt(rm, L"Config", 0) == 1 || !g_service.IsConfigured();
  const bool restart = g_service.Configure(toUtf8(tokenW), wsPort, toUtf8(originW), owner);
  if (restart) {
    g_service.StopServer();
  }
  if (!g_service.IsRunning()) {
    g_service.StartServer();
  }
}

PLUGIN_EXPORT double Update(void* data) {
  Measure* measure = (Measure*)data;
  if (!measure) return 0;
  {
    // 诊断信息变化时写入 Rainmeter 日志（只在本线程调用 RmLog，避免跨线程）
    std::string message;
    void* logRm = nullptr;
    {
      std::lock_guard<std::mutex> lock(g_service.mutex);
      message = g_service.lastMessage;
      logRm = g_service.logRm;
    }
    static std::string logged;
    if (message != logged) {
      logged = message;
      if (logRm && !message.empty()) {
        std::wstring wide = Utf8ToWide(message);
        rmapi::Log(logRm, LOG_NOTICE, wide.c_str());
      }
    }
  }
  BridgeService::View v = g_service.Snapshot();
  const std::wstring& field = measure->field;
  auto eq = [&](const wchar_t* name) { return _wcsicmp(field.c_str(), name) == 0; };
  // 只有连接断开（或没有歌词 / 没有曲目 / 已播放结束）才显示占位文字；
  // 连接还在但状态消息暂未更新（stale）时保留最后已知的歌词。
  bool unavailable = !v.connected || !v.hasLyrics || v.playback == "idle" || v.playback == "ended";

  if (eq(L"CurrentLyric")) {
    measure->value = unavailable ? std::wstring(kPlaceholder) : v.cur;
    measure->number = (double)v.lineIndex;
  } else if (eq(L"PreviousLyric")) {
    measure->value = unavailable ? std::wstring() : v.prev;
  } else if (eq(L"NextLyric")) {
    measure->value = unavailable ? std::wstring() : v.next;
  } else if (eq(L"Title")) {
    measure->value = v.connected ? v.title : std::wstring();
  } else if (eq(L"Artist")) {
    measure->value = v.connected ? v.artist : std::wstring();
  } else if (eq(L"Album")) {
    measure->value = v.connected ? v.album : std::wstring();
  } else if (eq(L"ConnectionState")) {
    measure->value = Utf8ToWide(v.connection);
  } else if (eq(L"PlaybackState")) {
    measure->value = Utf8ToWide(v.playback);
  } else if (eq(L"PositionMs")) {
    measure->number = v.positionMs;
    measure->value = std::to_wstring((long long)v.positionMs);
  } else if (eq(L"DurationMs")) {
    measure->number = v.durationMs;
    measure->value = std::to_wstring((long long)v.durationMs);
  } else if (eq(L"HasLyrics")) {
    measure->number = v.hasLyrics ? 1 : 0;
    measure->value = v.hasLyrics ? L"1" : L"0";
  } else if (eq(L"CurrentLineIndex")) {
    measure->number = (double)v.lineIndex;
    measure->value = std::to_wstring(v.lineIndex);
  } else {
    measure->value.clear();
  }
  return measure->number;
}

PLUGIN_EXPORT LPCWSTR GetString(void* data) {
  Measure* measure = (Measure*)data;
  if (!measure) return L"";
  return measure->value.c_str();
}

PLUGIN_EXPORT void ExecuteBang(void* data, LPCWSTR args) {
  (void)data;
  (void)args;
  // 反向控制（play/pause/next/previous）按 P1 计划，当前版本不实现。
}

PLUGIN_EXPORT void Finalize(void* data) {
  Measure* measure = (Measure*)data;
  if (!measure) return;
  delete measure;
  std::lock_guard<std::mutex> lock(g_refMutex);
  g_refCount -= 1;
  if (g_refCount <= 0) {
    g_refCount = 0;
    g_service.StopServer();
  }
}
