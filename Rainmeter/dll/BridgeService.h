#pragma once
#define NOMINMAX
#define WIN32_LEAN_AND_MEAN
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>

#include <algorithm>
#include <atomic>
#include <cctype>
#include <chrono>
#include <cstdlib>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <mutex>
#include <string>
#include <thread>
#include <vector>

namespace lyrics {

inline constexpr const wchar_t* kPlaceholder = L"rainmeter歌词组件";
const long long kStaleMs = 15000;  // 超过这么久没收到状态就视为状态过期（连接仍存活，保留最后歌词）
const long long kPingIntervalMs = 5000;   // 插件主动发送 WebSocket ping 的间隔
const long long kPongTimeoutMs = 15000;   // 这么久没收到任何帧（含 pong）就认为连接已断
const size_t kMaxFrame = 256 * 1024;

inline long long NowSteadyMs() {
  using namespace std::chrono;
  return duration_cast<milliseconds>(steady_clock::now().time_since_epoch()).count();
}

inline std::wstring Utf8ToWide(const std::string& text) {
  if (text.empty()) return std::wstring();
  int size = MultiByteToWideChar(CP_UTF8, 0, text.data(), (int)text.size(), nullptr, 0);
  if (size <= 0) return std::wstring();
  std::wstring out(size, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, text.data(), (int)text.size(), &out[0], size);
  return out;
}

/* ------------------------------ 共享状态 ------------------------------ */

struct LyricLine {
  long long atMs = 0;
  std::wstring text;
};

struct BridgeService {
  std::mutex mutex;

  // 配置（来自皮肤文件）
  std::string token;
  int port = 18765;
  std::string allowedOrigin;  // 空 = 不限制；可逗号分隔多个 Origin
  bool configured = false;

  void SetMessageLocked(const std::string& text) { lastMessage = text; }

  // 诊断：最近一次错误/状态说明（由 Update 在 Rainmeter 线程里写日志，避免跨线程调用 RmLog）
  std::string lastMessage;
  void* logRm = nullptr;

  void SetLogTarget(void* rm) {
    std::lock_guard<std::mutex> lock(mutex);
    logRm = rm;
  }

  void SetMessage(const std::string& text) {
    std::lock_guard<std::mutex> lock(mutex);
    lastMessage = text;
  }


  // 服务端
  std::atomic<bool> running{false};
  SOCKET listenSocket = INVALID_SOCKET;
  std::thread acceptThread;
  std::atomic<uint64_t> nextConnId{1};
  std::atomic<uint64_t> activeConnId{0};
  // 已连接的客户端 socket 与线程：StopServer 时统一 shutdown 并 join
  std::vector<SOCKET> clientSockets;
  std::vector<std::thread> clientThreads;
  // 最近一次收到任意消息（活性）与最近一次收到播放状态（位置外推用）
  long long lastPlaybackMs = 0;

  // 会话状态
  bool connected = false;
  std::string sessionId;
  long long lastRecvMs = 0;  // 最近一次收到任意消息（活性）
  long long seq = 0;
  long long trackEpoch = -1;
  std::wstring title, artist, album;
  std::string trackId;
  std::vector<LyricLine> lines;
  std::string playState = "idle";
  double positionMs = 0;
  double durationMs = 0;
  double rate = 1;
  long long anchorClockMs = 0;

  bool IsRunning() { return running.load(); }

  enum class RecvResult { Ok, Timeout, Closed };

  // ---------------- 读状态（供 measure 调用） ----------------

  struct View {
    bool connected = false;
    bool fresh = false;
    bool hasTrack = false;
    bool hasLyrics = false;
    std::string connection = "disconnected";
    std::string playback = "idle";
    std::wstring title, artist, album;
    std::wstring prev, cur, next;
    double positionMs = 0;
    double durationMs = 0;
    int lineIndex = -1;
  };

  bool Configure(const std::string& newToken, int newPort, const std::string& origin, bool owner);
  bool IsConfigured();
  void StartServer();
  void StopServer();
  void AcceptLoop();
  static RecvResult RecvExact(SOCKET s, char* buf, size_t len);
  static void SendAll(SOCKET s, const char* data, size_t len);
  static void WsSend(SOCKET s, int opcode, const std::string& payload);
  static void WsSendJson(SOCKET s, const std::string& json);
  bool OriginAllowed(const std::string& origin);
  void HandleClient(SOCKET s, uint64_t connId);
  void HandleMessage(SOCKET s, uint64_t connId, const std::string& payload, bool& authenticated);
  static double EstimatePosition(double pos, double dur, double rt, const std::string& st,
                               long long anchorClock, long long now);
  View Snapshot();
};

}  // namespace lyrics
