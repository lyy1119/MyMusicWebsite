#include "BridgeService.h"

namespace lyrics {

// 配置由第一个 Reload（或皮肤里带 Config=1 的 Measure）决定。
// 其它 Measure 再读到不同配置时不会覆盖，避免多个 Measure 反复重启监听。
bool BridgeService::Configure(const std::string& newToken, int newPort, const std::string& origin, bool owner) {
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

bool BridgeService::IsConfigured() {
  std::lock_guard<std::mutex> lock(mutex);
  return configured;
}

void BridgeService::StartServer() {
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

void BridgeService::StopServer() {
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

void BridgeService::AcceptLoop() {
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

}  // namespace lyrics
