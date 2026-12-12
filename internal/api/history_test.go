package api

import (
	"net/http"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// TestHistoryCompletedFlagClearsResume 验证显式 completed 会清空「继续播放」续播点。
func TestHistoryCompletedFlagClearsResume(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-hist", "histuser", "hist@example.com", "user", "pass12345")
	tok := env.login("histuser", "pass12345")
	file := env.mkFile("file-hist", "sha-hist", "audio", "audio/mpeg")
	entry, err := env.st.CreateEntry(t.Context(), store.Entry{
		ID: "e-hist", Kind: "song", Title: "进度测试", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{{FileID: file.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	// 听了一半 → 出现在「继续播放」里
	rec := env.do(http.MethodPost, "/api/me/history", map[string]any{
		"entry_id": entry.ID, "position_ms": 30_000, "duration_ms": 200_000, "source": "direct",
	}, tok)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("上报进度应 204，实际 %d %s", rec.Code, rec.Body.String())
	}
	list := decodeJSONBody(t, env.do(http.MethodGet, "/api/me/history?status=in_progress", nil, tok).Body.Bytes())
	if len(list["items"].([]any)) != 1 {
		t.Fatalf("应有 1 条进行中记录，实际 %v", list["total"])
	}

	// 切歌时带 completed=true（位置还在 30s）→ 立刻不再算「继续播放」
	rec = env.do(http.MethodPost, "/api/me/history", map[string]any{
		"entry_id": entry.ID, "position_ms": 30_000, "duration_ms": 200_000,
		"source": "direct", "completed": true,
	}, tok)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("标记完成应 204，实际 %d", rec.Code)
	}
	list = decodeJSONBody(t, env.do(http.MethodGet, "/api/me/history?status=in_progress", nil, tok).Body.Bytes())
	if n := len(list["items"].([]any)); n != 0 {
		t.Fatalf("标记完成后不应再有进行中记录，实际 %d", n)
	}
	// 但收听记录本身还在（completed 过滤能看到）
	done := decodeJSONBody(t, env.do(http.MethodGet, "/api/me/history?status=completed", nil, tok).Body.Bytes())
	if len(done["items"].([]any)) != 1 {
		t.Fatalf("已完成记录应保留，实际 %v", done["total"])
	}
}

// TestHistoryPerUserIsolation 验证不同用户的进度互不影响（同一设备先后登录）。
func TestHistoryPerUserIsolation(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-h1", "huser1", "h1@example.com", "user", "pass12345")
	tok1 := env.login("huser1", "pass12345")
	env.mkUser("u-h2", "huser2", "h2@example.com", "user", "pass12345")
	tok2 := env.login("huser2", "pass12345")

	file := env.mkFile("file-iso", "sha-iso", "audio", "audio/mpeg")
	entry, err := env.st.CreateEntry(t.Context(), store.Entry{
		ID: "e-iso", Kind: "song", Title: "隔离", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, []store.NewRelation{{FileID: file.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"}})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	// 用户1 听到 120s
	env.do(http.MethodPost, "/api/me/history", map[string]any{
		"entry_id": entry.ID, "position_ms": 120_000, "duration_ms": 300_000, "source": "direct",
	}, tok1)

	// 用户2 看不到用户1的进度
	list2 := decodeJSONBody(t, env.do(http.MethodGet, "/api/me/history?status=in_progress", nil, tok2).Body.Bytes())
	if n := len(list2["items"].([]any)); n != 0 {
		t.Fatalf("用户2 不应看到用户1 的进度，实际 %d 条", n)
	}

	// 用户2 自己也听同一首（30s），两者互不覆盖
	env.do(http.MethodPost, "/api/me/history", map[string]any{
		"entry_id": entry.ID, "position_ms": 30_000, "duration_ms": 300_000, "source": "direct",
	}, tok2)
	list1 := decodeJSONBody(t, env.do(http.MethodGet, "/api/me/history?status=in_progress", nil, tok1).Body.Bytes())
	item1 := list1["items"].([]any)[0].(map[string]any)
	if pos := item1["position_ms"].(float64); pos != 120_000 {
		t.Fatalf("用户1 的进度应保持 120s，实际 %v", pos)
	}
	list2 = decodeJSONBody(t, env.do(http.MethodGet, "/api/me/history?status=in_progress", nil, tok2).Body.Bytes())
	item2 := list2["items"].([]any)[0].(map[string]any)
	if pos := item2["position_ms"].(float64); pos != 30_000 {
		t.Fatalf("用户2 的进度应为 30s，实际 %v", pos)
	}
}
