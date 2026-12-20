// MyMusicLyrics：Rainmeter 桌面歌词插件（WebSocket 服务端 + 播放状态缓存 + 歌词时间轴）
//
// 协议与 Rainmeter/skin/MyMusicLyrics/Lyrics.ini、Web 侧 Web/src/desktop/bridge.ts 一致：
//   Web 先连 ws://127.0.0.1:<Port>/ws 并发送 hello（pairingToken 与皮肤的 Token 一致）
//   插件回 welcome（sessionId），之后接收 snapshot（曲目+完整歌词时间轴+播放位置）
//   和 state（高频播放位置校准）。插件按本机单调时钟外推位置并二分查找当前歌词。
//
// 导出函数即 Rainmeter 插件标准 Measure 接口，Field 选项决定输出哪个字段。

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

#include "RainmeterAPI.h"

#pragma comment(lib, "ws2_32.lib")

namespace {

const wchar_t* kPlaceholder = L"rainmeter歌词组件";
const long long kStaleMs = 15000;  // 超过这么久没收到状态就视为失联
const size_t kMaxFrame = 256 * 1024;

long long NowSteadyMs() {
  using namespace std::chrono;
  return duration_cast<milliseconds>(steady_clock::now().time_since_epoch()).count();
}

std::wstring Utf8ToWide(const std::string& text) {
  if (text.empty()) return std::wstring();
  int size = MultiByteToWideChar(CP_UTF8, 0, text.data(), (int)text.size(), nullptr, 0);
  if (size <= 0) return std::wstring();
  std::wstring out(size, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, text.data(), (int)text.size(), &out[0], size);
  return out;
}

/* ------------------------------ 最小 JSON 解析 ------------------------------ */

struct JValue {
  enum Kind { NUL, BOOL, NUM, STR, ARR, OBJ } kind = NUL;
  bool b = false;
  double n = 0;
  std::string s;
  std::vector<JValue> a;
  std::vector<std::pair<std::string, JValue>> o;

  const JValue* get(const std::string& key) const {
    if (kind != OBJ) return nullptr;
    for (const auto& kv : o) {
      if (kv.first == key) return &kv.second;
    }
    return nullptr;
  }
};

struct JParser {
  const std::string& text;
  size_t pos = 0;
  explicit JParser(const std::string& t) : text(t) {}

  void SkipWs() {
    while (pos < text.size() && (text[pos] == ' ' || text[pos] == '\n' ||
                                 text[pos] == '\r' || text[pos] == '\t')) {
      ++pos;
    }
  }

  static void AppendUtf8(std::string& out, unsigned int cp) {
    if (cp <= 0x7F) {
      out.push_back((char)cp);
    } else if (cp <= 0x7FF) {
      out.push_back((char)(0xC0 | (cp >> 6)));
      out.push_back((char)(0x80 | (cp & 0x3F)));
    } else if (cp <= 0xFFFF) {
      out.push_back((char)(0xE0 | (cp >> 12)));
      out.push_back((char)(0x80 | ((cp >> 6) & 0x3F)));
      out.push_back((char)(0x80 | (cp & 0x3F)));
    } else {
      out.push_back((char)(0xF0 | (cp >> 18)));
      out.push_back((char)(0x80 | ((cp >> 12) & 0x3F)));
      out.push_back((char)(0x80 | ((cp >> 6) & 0x3F)));
      out.push_back((char)(0x80 | (cp & 0x3F)));
    }
  }

  bool ParseString(std::string& out) {
    if (pos >= text.size() || text[pos] != '"') return false;
    ++pos;
    out.clear();
    while (pos < text.size()) {
      char c = text[pos++];
      if (c == '"') return true;
      if (c == '\\') {
        if (pos >= text.size()) return false;
        char e = text[pos++];
        switch (e) {
          case '"': out.push_back('"'); break;
          case '\\': out.push_back('\\'); break;
          case '/': out.push_back('/'); break;
          case 'b': out.push_back('\b'); break;
          case 'f': out.push_back('\f'); break;
          case 'n': out.push_back('\n'); break;
          case 'r': out.push_back('\r'); break;
          case 't': out.push_back('\t'); break;
          case 'u': {
            if (pos + 4 > text.size()) return false;
            unsigned int cp = 0;
            for (int i = 0; i < 4; ++i) {
              char h = text[pos++];
              cp <<= 4;
              if (h >= '0' && h <= '9') cp |= (unsigned int)(h - '0');
              else if (h >= 'a' && h <= 'f') cp |= (unsigned int)(h - 'a' + 10);
              else if (h >= 'A' && h <= 'F') cp |= (unsigned int)(h - 'A' + 10);
              else return false;
            }
            AppendUtf8(out, cp);
            break;
          }
          default: return false;
        }
      } else {
        out.push_back(c);
      }
    }
    return false;
  }

  bool ParseValue(JValue& out, int depth) {
    if (depth > 12) return false;
    SkipWs();
    if (pos >= text.size()) return false;
    char c = text[pos];
    if (c == '{') {
      ++pos;
      out.kind = JValue::OBJ;
      SkipWs();
      if (pos < text.size() && text[pos] == '}') { ++pos; return true; }
      while (true) {
        SkipWs();
        std::string key;
        if (!ParseString(key)) return false;
        SkipWs();
        if (pos >= text.size() || text[pos] != ':') return false;
        ++pos;
        JValue val;
        if (!ParseValue(val, depth + 1)) return false;
        out.o.emplace_back(key, std::move(val));
        SkipWs();
        if (pos < text.size() && text[pos] == ',') { ++pos; continue; }
        if (pos < text.size() && text[pos] == '}') { ++pos; return true; }
        return false;
      }
    }
    if (c == '[') {
      ++pos;
      out.kind = JValue::ARR;
      SkipWs();
      if (pos < text.size() && text[pos] == ']') { ++pos; return true; }
      while (true) {
        JValue val;
        if (!ParseValue(val, depth + 1)) return false;
        out.a.push_back(std::move(val));
        SkipWs();
        if (pos < text.size() && text[pos] == ',') { ++pos; continue; }
        if (pos < text.size() && text[pos] == ']') { ++pos; return true; }
        return false;
      }
    }
    if (c == '"') {
      out.kind = JValue::STR;
      return ParseString(out.s);
    }
    if (c == 't' && text.compare(pos, 4, "true") == 0) {
      pos += 4; out.kind = JValue::BOOL; out.b = true; return true;
    }
    if (c == 'f' && text.compare(pos, 5, "false") == 0) {
      pos += 5; out.kind = JValue::BOOL; out.b = false; return true;
    }
    if (c == 'n' && text.compare(pos, 4, "null") == 0) {
      pos += 4; out.kind = JValue::NUL; return true;
    }
    size_t start = pos;
    if (pos < text.size() && (text[pos] == '-' || text[pos] == '+')) ++pos;
    while (pos < text.size() && (isdigit((unsigned char)text[pos]) || text[pos] == '.' ||
                                 text[pos] == 'e' || text[pos] == 'E' ||
                                 text[pos] == '+' || text[pos] == '-')) {
      ++pos;
    }
    if (pos == start) return false;
    out.kind = JValue::NUM;
    out.n = atof(text.substr(start, pos - start).c_str());
    return true;
  }
};

/* ------------------------------ SHA1 + Base64 ------------------------------ */

struct Sha1 {
  uint32_t h[5] = {0x67452301u, 0xEFCDAB89u, 0x98BADCFEu, 0x10325476u, 0xC3D2E1F0u};

  static uint32_t Rotl(uint32_t v, int bits) { return (v << bits) | (v >> (32 - bits)); }

  void Process(const unsigned char* block) {
    uint32_t w[80];
    for (int i = 0; i < 16; ++i) {
      w[i] = (uint32_t(block[i * 4]) << 24) | (uint32_t(block[i * 4 + 1]) << 16) |
             (uint32_t(block[i * 4 + 2]) << 8) | uint32_t(block[i * 4 + 3]);
    }
    for (int i = 16; i < 80; ++i) {
      w[i] = Rotl(w[i - 3] ^ w[i - 8] ^ w[i - 14] ^ w[i - 16], 1);
    }
    uint32_t a = h[0], b = h[1], c = h[2], d = h[3], e = h[4];
    for (int i = 0; i < 80; ++i) {
      uint32_t f, k;
      if (i < 20) { f = (b & c) | ((~b) & d); k = 0x5A827999u; }
      else if (i < 40) { f = b ^ c ^ d; k = 0x6ED9EBA1u; }
      else if (i < 60) { f = (b & c) | (b & d) | (c & d); k = 0x8F1BBCDCu; }
      else { f = b ^ c ^ d; k = 0xCA62C1D6u; }
      uint32_t t = Rotl(a, 5) + f + e + k + w[i];
      e = d; d = c; c = Rotl(b, 30); b = a; a = t;
    }
    h[0] += a; h[1] += b; h[2] += c; h[3] += d; h[4] += e;
  }

  void Update(const std::string& data) {
    std::string buf = data;
    buf.push_back((char)0x80);
    while (buf.size() % 64 != 56) buf.push_back('\0');
    uint64_t bits = uint64_t(data.size()) * 8;
    for (int i = 7; i >= 0; --i) buf.push_back((char)((bits >> (8 * i)) & 0xFF));
    for (size_t i = 0; i + 64 <= buf.size(); i += 64) {
      Process(reinterpret_cast<const unsigned char*>(&buf[i]));
    }
  }

  std::string Digest() const {
    std::string out;
    out.resize(20);
    for (int i = 0; i < 5; ++i) {
      out[i * 4] = (char)((h[i] >> 24) & 0xFF);
      out[i * 4 + 1] = (char)((h[i] >> 16) & 0xFF);
      out[i * 4 + 2] = (char)((h[i] >> 8) & 0xFF);
      out[i * 4 + 3] = (char)(h[i] & 0xFF);
    }
    return out;
  }
};

std::string Base64(const std::string& in) {
  static const char* table = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
  std::string out;
  size_t i = 0;
  while (i + 2 < in.size()) {
    unsigned int n = (unsigned char)in[i] << 16 | (unsigned char)in[i + 1] << 8 | (unsigned char)in[i + 2];
    out.push_back(table[(n >> 18) & 63]);
    out.push_back(table[(n >> 12) & 63]);
    out.push_back(table[(n >> 6) & 63]);
    out.push_back(table[n & 63]);
    i += 3;
  }
  if (i + 1 == in.size()) {
    unsigned int n = (unsigned char)in[i] << 16;
    out.push_back(table[(n >> 18) & 63]);
    out.push_back(table[(n >> 12) & 63]);
    out.push_back('=');
    out.push_back('=');
  } else if (i + 2 == in.size()) {
    unsigned int n = (unsigned char)in[i] << 16 | (unsigned char)in[i + 1] << 8;
    out.push_back(table[(n >> 18) & 63]);
    out.push_back(table[(n >> 12) & 63]);
    out.push_back(table[(n >> 6) & 63]);
    out.push_back('=');
  }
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

  // 配置由第一个 Reload（或皮肤里带 Config=1 的 Measure）决定。
  // 其它 Measure 再读到不同配置时不会覆盖，避免多个 Measure 反复重启监听。
  bool Configure(const std::string& newToken, int newPort, const std::string& origin, bool owner) {
    bool restart = false;
    {
      std::lock_guard<std::mutex> lock(mutex);
      if (configured && !owner) return false;
      restart = configured && (newPort != port || newToken != token || origin != allowedOrigin);
      token = newToken;
      port = newPort;
      allowedOrigin = origin;
      configured = true;
    }
    return restart;
  }

  bool IsConfigured() {
    std::lock_guard<std::mutex> lock(mutex);
    return configured;
  }

  void StartServer() {
    if (running.exchange(true)) return;
    listenSocket = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    if (listenSocket == INVALID_SOCKET) {
      running.store(false);
      return;
    }
    BOOL reuse = TRUE;
    setsockopt(listenSocket, SOL_SOCKET, SO_REUSEADDR, (const char*)&reuse, sizeof(reuse));
    sockaddr_in addr{};
    addr.sin_family = AF_INET;
    addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    addr.sin_port = htons((u_short)port);
    if (bind(listenSocket, (sockaddr*)&addr, sizeof(addr)) != 0 || listen(listenSocket, 4) != 0) {
      SetMessage("监听 127.0.0.1:" + std::to_string(port) + " 失败（端口被占用？err=" +
                 std::to_string(WSAGetLastError()) + "）");
      closesocket(listenSocket);
      listenSocket = INVALID_SOCKET;
      running.store(false);
      return;
    }
    SetMessage("已监听 ws://127.0.0.1:" + std::to_string(port) + "/ws");
    acceptThread = std::thread([this]() { AcceptLoop(); });
  }

  void StopServer() {
    if (!running.exchange(false)) return;
    if (listenSocket != INVALID_SOCKET) {
      closesocket(listenSocket);
      listenSocket = INVALID_SOCKET;
    }
    if (acceptThread.joinable()) acceptThread.join();
    std::vector<std::thread> threads;
    {
      std::lock_guard<std::mutex> lock(mutex);
      // 先 shutdown 让客户端线程的 recv 返回，再在锁外 join（线程退出时要拿这把锁）
      for (SOCKET s : clientSockets) shutdown(s, SD_BOTH);
      threads.swap(clientThreads);
      clientSockets.clear();
      connected = false;
      sessionId.clear();
      lastRecvMs = 0;
      lastPlaybackMs = 0;
      activeConnId.store(0);
    }
    for (auto& t : threads) {
      if (t.joinable()) t.join();
    }
  }

  void AcceptLoop() {
    while (running.load()) {
      fd_set fds;
      FD_ZERO(&fds);
      FD_SET(listenSocket, &fds);
      timeval tv{0, 200000};
      int ready = select(0, &fds, nullptr, nullptr, &tv);
      if (ready <= 0) continue;
      SOCKET client = accept(listenSocket, nullptr, nullptr);
      if (client == INVALID_SOCKET) continue;
      uint64_t connId = nextConnId.fetch_add(1);
      {
        std::lock_guard<std::mutex> lock(mutex);
        if (clientSockets.size() >= 8) {  // 只服务本机浏览器，限制并发连接数
          closesocket(client);
          continue;
        }
        clientSockets.push_back(client);
        clientThreads.emplace_back(&BridgeService::HandleClient, this, client, connId);
      }
    }
  }

  enum class RecvResult { Ok, Timeout, Closed };

  // 读取固定长度：超时（空闲）与断开要区分开 —— 空闲时连接要保留，不能因为一段时间没消息就断开
  static RecvResult RecvExact(SOCKET s, char* buf, size_t len) {
    size_t got = 0;
    while (got < len) {
      int n = recv(s, buf + got, (int)(len - got), 0);
      if (n == 0) return RecvResult::Closed;
      if (n < 0) {
        int err = WSAGetLastError();
        if (err == WSAETIMEDOUT) return got == 0 ? RecvResult::Timeout : RecvResult::Closed;
        return RecvResult::Closed;
      }
      got += (size_t)n;
    }
    return RecvResult::Ok;
  }

  static void SendAll(SOCKET s, const char* data, size_t len) {
    size_t sent = 0;
    while (sent < len) {
      int n = send(s, data + sent, (int)(len - sent), 0);
      if (n <= 0) return;
      sent += (size_t)n;
    }
  }

  static void WsSend(SOCKET s, int opcode, const std::string& payload) {
    std::string head;
    head.push_back((char)(0x80 | opcode));
    size_t n = payload.size();
    if (n < 126) {
      head.push_back((char)n);
    } else if (n <= 65535) {
      head.push_back((char)126);
      head.push_back((char)((n >> 8) & 0xFF));
      head.push_back((char)(n & 0xFF));
    } else {
      head.push_back((char)127);
      for (int i = 7; i >= 0; --i) head.push_back((char)((uint64_t(n) >> (8 * i)) & 0xFF));
    }
    SendAll(s, head.data(), head.size());
    if (n) SendAll(s, payload.data(), payload.size());
  }

  static void WsSendJson(SOCKET s, const std::string& json) { WsSend(s, 1, json); }

  bool OriginAllowed(const std::string& origin) {
    if (allowedOrigin.empty()) return true;
    std::string list = allowedOrigin;
    // 本地调试地址始终放行
    if (origin == "http://127.0.0.1:" + std::to_string(port) ||
        origin == "http://localhost:" + std::to_string(port)) {
      return true;
    }
    size_t start = 0;
    while (start <= list.size()) {
      size_t comma = list.find(',', start);
      std::string item = list.substr(start, comma == std::string::npos ? std::string::npos : comma - start);
      // trim
      size_t a = item.find_first_not_of(" \t");
      size_t b = item.find_last_not_of(" \t");
      if (a != std::string::npos) item = item.substr(a, b - a + 1);
      if (item == origin) return true;
      if (comma == std::string::npos) break;
      start = comma + 1;
    }
    return false;
  }

  void HandleClient(SOCKET s, uint64_t connId) {
    std::string request;
    char buf[4096];
    // 1) HTTP 请求头
    DWORD timeout = 5000;
    setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, (const char*)&timeout, sizeof(timeout));
    while (request.find("\r\n\r\n") == std::string::npos) {
      int n = recv(s, buf, sizeof(buf), 0);
      if (n <= 0) { closesocket(s); return; }
      request.append(buf, n);
      if (request.size() > 16384) { closesocket(s); return; }
    }
    std::string lower = request;
    for (char& c : lower) c = (char)tolower((unsigned char)c);
    auto headerValue = [&](const std::string& name) -> std::string {
      size_t pos = lower.find("\r\n" + name + ":");
      if (pos == std::string::npos) return std::string();
      size_t start = lower.find(':', pos + 2) + 1;
      size_t end = lower.find("\r\n", start);
      std::string value = request.substr(start, end - start);
      size_t a = value.find_first_not_of(" \t");
      size_t b = value.find_last_not_of(" \t");
      if (a == std::string::npos) return std::string();
      return value.substr(a, b - a + 1);
    };
    auto asciiLower = [](std::string text) {
      for (char& c : text) c = (char)tolower((unsigned char)c);
      return text;
    };
    // RFC 6455：Connection / Upgrade 的 token 按 ASCII 不区分大小写、逗号分隔精确匹配
    auto hasToken = [&](const std::string& value, const std::string& expectedLower) {
      std::string item;
      std::string lowered = asciiLower(value);
      size_t start = 0;
      while (start <= lowered.size()) {
        size_t comma = lowered.find(',', start);
        item = lowered.substr(start, comma == std::string::npos ? std::string::npos : comma - start);
        size_t a = item.find_first_not_of(" \t");
        size_t b = item.find_last_not_of(" \t");
        if (a != std::string::npos && item.substr(a, b - a + 1) == expectedLower) return true;
        if (comma == std::string::npos) break;
        start = comma + 1;
      }
      return false;
    };
    const std::string upgrade = headerValue("upgrade");
    const std::string key = headerValue("sec-websocket-key");
    const std::string origin = headerValue("origin");
    const std::string version = headerValue("sec-websocket-version");
    const bool isWs = hasToken(upgrade, "websocket") && hasToken(headerValue("connection"), "upgrade");
    // 第一行：要求 GET <路径> HTTP/1.1，路径为 /ws
    bool pathOk = false;
    {
      size_t eol = request.find("\r\n");
      std::string line = eol == std::string::npos ? request : request.substr(0, eol);
      size_t sp1 = line.find(' ');
      size_t sp2 = sp1 == std::string::npos ? std::string::npos : line.find(' ', sp1 + 1);
      if (sp1 != std::string::npos && sp2 != std::string::npos) {
        std::string method = line.substr(0, sp1);
        std::string target = line.substr(sp1 + 1, sp2 - sp1 - 1);
        std::string proto = line.substr(sp2 + 1);
        pathOk = (method == "GET" && proto.rfind("HTTP/1.1", 0) == 0 &&
                  (target == "/ws" || target.rfind("/ws?", 0) == 0));
      }
    }
    bool keyOk = key.size() == 24 && key.compare(22, 2, "==") == 0;
    bool versionOk = !version.empty() && version == "13";
    if (!isWs || !pathOk || !keyOk || !versionOk || !OriginAllowed(origin)) {
      std::string body;
      int status = 400;
      if (!isWs || !pathOk || !keyOk || !versionOk) {
        body = "Bad WebSocket request";
        SetMessage(!isWs ? "拒绝握手：Upgrade/Connection 头不合法"
                         : (!pathOk ? "拒绝握手：路径不是 /ws"
                                    : (!versionOk ? "拒绝握手：Sec-WebSocket-Version 不是 13"
                                                  : "拒绝握手：Sec-WebSocket-Key 不合法")));
      } else {
        body = "Origin not allowed";
        status = 403;
        SetMessage("拒绝连接：AllowedOrigin 不匹配（" + origin + "）");
      }
      std::string resp = "HTTP/1.1 " + std::to_string(status) + (status == 403 ? " Forbidden" : " Bad Request") +
                         "\r\nContent-Length: " + std::to_string(body.size()) +
                         "\r\nConnection: close\r\n\r\n" + body;
      SendAll(s, resp.data(), resp.size());
      closesocket(s);
      return;
    }
    Sha1 sha;
    sha.Update(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11");
    std::string accept = Base64(sha.Digest());
    std::string resp =
        "HTTP/1.1 101 Switching Protocols\r\n"
        "Upgrade: websocket\r\n"
        "Connection: Upgrade\r\n"
        "Sec-WebSocket-Accept: " + accept + "\r\n\r\n";
    SendAll(s, resp.data(), resp.size());

    bool authenticated = false;
    const long long connStart = NowSteadyMs();
    DWORD ioTimeout = 5000;
    setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, (const char*)&ioTimeout, sizeof(ioTimeout));

    std::string fragmented;
    while (running.load()) {
      unsigned char head[2];
      RecvResult hr = RecvExact(s, (char*)head, 2);
      if (hr == RecvResult::Timeout) {
        // 空闲：连接保持；但一直不认证的连接 10 秒后关闭
        if (!authenticated && NowSteadyMs() - connStart > 10000) break;
        continue;
      }
      if (hr != RecvResult::Ok) break;
      int opcode = head[0] & 0x0F;
      bool fin = (head[0] & 0x80) != 0;
      bool masked = (head[1] & 0x80) != 0;
      uint64_t len = head[1] & 0x7F;
      if (len == 126) {
        unsigned char ext[2];
        if (RecvExact(s, (char*)ext, 2) != RecvResult::Ok) break;
        len = ((uint64_t)ext[0] << 8) | ext[1];
      } else if (len == 127) {
        unsigned char ext[8];
        if (RecvExact(s, (char*)ext, 8) != RecvResult::Ok) break;
        len = 0;
        for (int i = 0; i < 8; ++i) len = (len << 8) | ext[i];
      }
      if (len > kMaxFrame) break;
      unsigned char mask[4] = {0, 0, 0, 0};
      if (masked && RecvExact(s, (char*)mask, 4) != RecvResult::Ok) break;
      std::string payload(len, '\0');
      if (len && RecvExact(s, &payload[0], (size_t)len) != RecvResult::Ok) break;
      if (masked) {
        for (size_t i = 0; i < payload.size(); ++i) payload[i] = (char)(payload[i] ^ mask[i % 4]);
      }
      if (opcode == 8) {
        WsSend(s, 8, std::string());
        break;
      }
      if (opcode == 9) {
        WsSend(s, 10, payload);
        continue;
      }
      if (opcode == 10) continue;
      if (opcode == 1) {
        fragmented = payload;
      } else if (opcode == 0 && !fragmented.empty()) {
        fragmented += payload;
      } else {
        continue;
      }
      if (!fin) continue;
      HandleMessage(s, connId, fragmented, authenticated);
      if (authenticated && activeConnId.load() != connId) break;
    }

    {
      std::lock_guard<std::mutex> lock(mutex);
      clientSockets.erase(std::remove(clientSockets.begin(), clientSockets.end(), s),
                          clientSockets.end());
      if (activeConnId.load() == connId) {
        connected = false;
        lastRecvMs = 0;
        lastPlaybackMs = 0;
        sessionId.clear();
        activeConnId.store(0);
      }
    }
    closesocket(s);
  }

  void HandleMessage(SOCKET s, uint64_t connId, const std::string& payload, bool& authenticated) {
    JValue root;
    JParser parser(payload);
    if (!parser.ParseValue(root, 0) || root.kind != JValue::OBJ) {
      WsSendJson(s, "{\"v\":1,\"type\":\"error\",\"code\":\"BAD_JSON\"}");
      return;
    }
    const JValue* typeVal = root.get("type");
    std::string type = (typeVal && typeVal->kind == JValue::STR) ? typeVal->s : "";

    if (!authenticated) {
      if (type != "hello") {
        WsSendJson(s, "{\"v\":1,\"type\":\"error\",\"code\":\"AUTH_REQUIRED\"}");
        return;
      }
      const JValue* tokenVal = root.get("pairingToken");
      std::string given = (tokenVal && tokenVal->kind == JValue::STR) ? tokenVal->s : "";
      std::string expected;
      {
        std::lock_guard<std::mutex> lock(mutex);
        expected = token;
      }
      if (expected.empty() || given != expected) {
        SetMessage(expected.empty() ? "连接失败：皮肤里没有设置 Token" : "连接失败：连接密钥不匹配");
        WsSendJson(s, "{\"v\":1,\"type\":\"error\",\"code\":\"AUTH_FAILED\"}");
        return;
      }
      SetMessage("网页已连接并认证成功");
      authenticated = true;
      std::string newSession = "s-" + std::to_string(NowSteadyMs()) + "-" + std::to_string(rand());
      {
        std::lock_guard<std::mutex> lock(mutex);
        activeConnId.store(connId);
        connected = true;
        sessionId = newSession;
        lastRecvMs = NowSteadyMs();
        seq = 0;
        trackEpoch = -1;
        lastPlaybackMs = 0;
        title.clear(); artist.clear(); album.clear(); trackId.clear();
        lines.clear();
        playState = "idle"; positionMs = 0; durationMs = 0; rate = 1; anchorClockMs = lastRecvMs;
      }
      WsSendJson(s, "{\"v\":1,\"type\":\"welcome\",\"sessionId\":\"" + newSession +
                        "\",\"capabilities\":[\"lyrics\",\"playbackState\"]}");
      return;
    }

    if (activeConnId.load() != connId) {
      WsSendJson(s, "{\"v\":1,\"type\":\"error\",\"code\":\"STALE_CONNECTION\"}");
      return;
    }
    if (type != "snapshot" && type != "state" && type != "lyrics") {
      if (type == "ping") {
        {  // 心跳只刷新连接活性，不改变播放状态新鲜度
          std::lock_guard<std::mutex> lock(mutex);
          lastRecvMs = NowSteadyMs();
        }
        WsSendJson(s, "{\"v\":1,\"type\":\"pong\"}");
      }
      return;
    }
    const JValue* seqVal = root.get("seq");
    const JValue* epochVal = root.get("trackEpoch");
    const JValue* sidVal = root.get("sessionId");
    std::string givenSession = (sidVal && sidVal->kind == JValue::STR) ? sidVal->s : "";
    long long newSeq = (seqVal && seqVal->kind == JValue::NUM) ? (long long)seqVal->n : -1;
    long long newEpoch = (epochVal && epochVal->kind == JValue::NUM) ? (long long)epochVal->n : -1;
    {
      std::lock_guard<std::mutex> lock(mutex);
      if (givenSession != sessionId || newSeq <= seq || (newEpoch != trackEpoch && newEpoch < trackEpoch)) {
        WsSendJson(s, "{\"v\":1,\"type\":\"error\",\"code\":\"BAD_STATE\"}");
        return;
      }
      seq = newSeq;
      lastRecvMs = NowSteadyMs();
      lastPlaybackMs = lastRecvMs;
      if (type == "snapshot") {
        trackEpoch = newEpoch;
        const JValue* track = root.get("track");
        if (track && track->kind == JValue::OBJ) {
          const JValue* t = track->get("title");
          const JValue* a = track->get("artist");
          const JValue* al = track->get("album");
          const JValue* id = track->get("id");
          title = (t && t->kind == JValue::STR) ? Utf8ToWide(t->s) : std::wstring();
          artist = (a && a->kind == JValue::STR) ? Utf8ToWide(a->s) : std::wstring();
          album = (al && al->kind == JValue::STR) ? Utf8ToWide(al->s) : std::wstring();
          trackId = (id && id->kind == JValue::STR) ? id->s : "";
        }
        const JValue* lyrics = root.get("lyrics");
        lines.clear();
        if (lyrics && lyrics->kind == JValue::OBJ) {
          const JValue* arr = lyrics->get("lines");
          if (arr && arr->kind == JValue::ARR) {
            for (const JValue& line : arr->a) {
              if (line.kind != JValue::OBJ) continue;
              const JValue* at = line.get("atMs");
              const JValue* texts = line.get("texts");
              if (!at || at->kind != JValue::NUM || !texts || texts->kind != JValue::ARR) continue;
              std::string joined;
              for (size_t i = 0; i < texts->a.size(); ++i) {
                if (texts->a[i].kind != JValue::STR) continue;
                if (!joined.empty()) joined += " / ";
                joined += texts->a[i].s;
              }
              LyricLine l;
              l.atMs = (long long)at->n;
              l.text = Utf8ToWide(joined);
              lines.push_back(std::move(l));
            }
            std::sort(lines.begin(), lines.end(),
                      [](const LyricLine& x, const LyricLine& y) { return x.atMs < y.atMs; });
          }
        }
      } else if (type == "lyrics") {
        // 可选：单独更新歌词时间轴（与 snapshot 同结构，这里忽略，等下一次 snapshot）
      }
      const JValue* playback = root.get("playback");
      if (playback && playback->kind == JValue::OBJ) {
        const JValue* st = playback->get("state");
        const JValue* pos = playback->get("positionMs");
        const JValue* dur = playback->get("durationMs");
        const JValue* rt = playback->get("rate");
        if (st && st->kind == JValue::STR) playState = st->s;
        if (pos && pos->kind == JValue::NUM) positionMs = pos->n;
        if (dur && dur->kind == JValue::NUM && dur->n > 0) durationMs = dur->n;
        if (rt && rt->kind == JValue::NUM && rt->n > 0) rate = rt->n;
        anchorClockMs = lastRecvMs;
      }
    }
    WsSendJson(s, "{\"v\":1,\"type\":\"ack\",\"seq\":" + std::to_string(newSeq) + "}");
  }

  // ---------------- 读状态（供 measure 调用） ----------------

  struct View {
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

  static double EstimatePosition(double pos, double dur, double rt, const std::string& st,
                                 long long anchorClock, long long now) {
    double p = pos;
    if (st == "playing") p += double(now - anchorClock) * rt;
    if (dur > 0) p = std::min(p, dur);
    return std::max(0.0, p);
  }

  View Snapshot() {
    View v;
    long long now = NowSteadyMs();
    std::lock_guard<std::mutex> lock(mutex);
    v.fresh = connected && lastRecvMs > 0 && now - lastRecvMs <= kStaleMs;
    const bool playbackFresh =
        v.fresh && lastPlaybackMs > 0 && now - lastPlaybackMs <= kStaleMs;
    v.connection = connected ? (v.fresh ? "connected" : "stale") : "disconnected";
    v.playback = playbackFresh ? playState : "idle";
    v.title = title;
    v.artist = artist;
    v.album = album;
    v.hasTrack = !title.empty() || !trackId.empty();
    v.hasLyrics = !lines.empty();
    // 断线或播放状态过期后冻结在最后上报的位置，不再继续外推
    v.positionMs = playbackFresh
                       ? EstimatePosition(positionMs, durationMs, rate, playState, anchorClockMs, now)
                       : std::min(positionMs, durationMs > 0 ? durationMs : positionMs);
    v.durationMs = durationMs;
    if (v.fresh && !lines.empty() && playState != "idle") {
      // 二分查找最后一个 atMs <= 当前位置
      int lo = 0, hi = (int)lines.size() - 1, found = -1;
      while (lo <= hi) {
        int mid = (lo + hi) / 2;
        if ((double)lines[mid].atMs <= v.positionMs) {
          found = mid;
          lo = mid + 1;
        } else {
          hi = mid - 1;
        }
      }
      v.lineIndex = found;
      v.cur = found >= 0 ? lines[found].text : std::wstring();
      v.prev = found - 1 >= 0 ? lines[found - 1].text : std::wstring();
      v.next = found + 1 < (int)lines.size() ? lines[found + 1].text : std::wstring();
    }
    return v;
  }
};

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
  bool unavailable = !v.fresh || !v.hasLyrics || v.playback == "idle";

  if (eq(L"CurrentLyric")) {
    measure->value = unavailable ? std::wstring(kPlaceholder) : v.cur;
    measure->number = (double)v.lineIndex;
  } else if (eq(L"PreviousLyric")) {
    measure->value = unavailable ? std::wstring() : v.prev;
  } else if (eq(L"NextLyric")) {
    measure->value = unavailable ? std::wstring() : v.next;
  } else if (eq(L"Title")) {
    measure->value = v.fresh ? v.title : std::wstring();
  } else if (eq(L"Artist")) {
    measure->value = v.fresh ? v.artist : std::wstring();
  } else if (eq(L"Album")) {
    measure->value = v.fresh ? v.album : std::wstring();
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
