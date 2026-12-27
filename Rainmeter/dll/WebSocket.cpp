#include "BridgeService.h"
#include "WebSocketHandshake.h"

namespace lyrics {

// 读取固定长度：超时（空闲）与断开要区分开 —— 空闲时连接要保留，不能因为一段时间没消息就断开
BridgeService::RecvResult BridgeService::RecvExact(SOCKET s, char* buf, size_t len) {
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

void BridgeService::SendAll(SOCKET s, const char* data, size_t len) {
  size_t sent = 0;
  while (sent < len) {
    int n = send(s, data + sent, (int)(len - sent), 0);
    if (n <= 0) return;
    sent += (size_t)n;
  }
}

void BridgeService::WsSend(SOCKET s, int opcode, const std::string& payload) {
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

void BridgeService::WsSendJson(SOCKET s, const std::string& json) { WsSend(s, 1, json); }

bool BridgeService::OriginAllowed(const std::string& origin) {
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

void BridgeService::HandleClient(SOCKET s, uint64_t connId) {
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
  long long lastSeenMs = connStart;  // 最近一次收到任意帧（文本 / pong），用于连接存活判定
  long long lastPingMs = 0;
  DWORD ioTimeout = 5000;
  setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, (const char*)&ioTimeout, sizeof(ioTimeout));

  std::string fragmented;
  while (running.load()) {
    unsigned char head[2];
    RecvResult hr = RecvExact(s, (char*)head, 2);
    if (hr == RecvResult::Timeout) {
      const long long now = NowSteadyMs();
      // 空闲：连接保持；但一直不认证的连接 10 秒后关闭
      if (!authenticated && now - connStart > 10000) break;
      if (authenticated) {
        // 网页进入后台后浏览器会节流 JS 定时器，状态消息可能很久才发一次；
        // 这里用 WebSocket ping 探测连接是否真的还在（浏览器网络层会自动回 pong，
        // 不依赖页面 JS），超过 kPongTimeoutMs 没有任何帧才断开连接。
        if (now - lastSeenMs > kPongTimeoutMs) break;
        if (now - lastPingMs >= kPingIntervalMs) {
          WsSend(s, 9, std::string());
          lastPingMs = now;
        }
      }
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
    lastSeenMs = NowSteadyMs();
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


}  // namespace lyrics
