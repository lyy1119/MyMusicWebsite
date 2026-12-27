#include "BridgeService.h"
#include "Json.h"

namespace lyrics {

void BridgeService::HandleMessage(SOCKET s, uint64_t connId, const std::string& payload, bool& authenticated) {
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

double BridgeService::EstimatePosition(double pos, double dur, double rt, const std::string& st,
                               long long anchorClock, long long now) {
  double p = pos;
  if (st == "playing") p += double(now - anchorClock) * rt;
  if (dur > 0) p = std::min(p, dur);
  return std::max(0.0, p);
}

BridgeService::View BridgeService::Snapshot() {
  View v;
  long long now = NowSteadyMs();
  std::lock_guard<std::mutex> lock(mutex);
  v.connected = connected;
  v.fresh = connected && lastRecvMs > 0 && now - lastRecvMs <= kStaleMs;
  const bool playbackFresh =
      v.fresh && lastPlaybackMs > 0 && now - lastPlaybackMs <= kStaleMs;
  v.connection = connected ? (v.fresh ? "connected" : "stale") : "disconnected";
  // 连接还在时保留最后已知的播放状态：状态消息被浏览器节流（stale）期间继续展示冻结的歌词，
  // 只有连接断开（connected=false）才回到 idle 并显示占位文字
  v.playback = connected ? playState : "idle";
  v.title = title;
  v.artist = artist;
  v.album = album;
  v.hasTrack = !title.empty() || !trackId.empty();
  v.hasLyrics = !lines.empty();
  // 播放状态过期后冻结在最后上报的位置，不再继续外推
  v.positionMs = playbackFresh
                     ? EstimatePosition(positionMs, durationMs, rate, playState, anchorClockMs, now)
                     : std::min(positionMs, durationMs > 0 ? durationMs : positionMs);
  v.durationMs = durationMs;
  if (v.connected && !lines.empty() && playState != "idle" && playState != "ended") {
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

}  // namespace lyrics
