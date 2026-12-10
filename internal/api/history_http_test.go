package api

import (
	"context"
	"net/http"
	"testing"
)

// TestHistoryHTTP 覆盖上报、列表、单条删除、清空。
func TestHistoryHTTP(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-hi", "hiowner", "hi@example.com", "user", "pass12345")
	tok := env.login("hiowner", "pass12345")
	entry := env.mkEntry("e-hi", owner.ID, "历史歌", "private")

	// 上报进度
	rec := env.do(http.MethodPost, "/api/me/history", map[string]any{
		"entry_id": entry.ID, "position_ms": 12000, "duration_ms": 200000, "source": "direct",
	}, tok)
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated && rec.Code != http.StatusNoContent {
		t.Fatalf("上报应成功，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 再次上报同一首：应 UPSERT 而不是新增
	rec = env.do(http.MethodPost, "/api/me/history", map[string]any{
		"entry_id": entry.ID, "position_ms": 30000, "duration_ms": 200000, "source": "direct",
	}, tok)
	if rec.Code >= 400 {
		t.Fatalf("二次上报应成功，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 列表
	rec = env.do(http.MethodGet, "/api/me/history", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("历史列表应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("同一首应只有一条记录，实际 %d", len(items))
	}
	first, _ := items[0].(map[string]any)
	if pos, _ := first["position_ms"].(float64); pos != 30000 {
		t.Fatalf("进度应被更新为 30000，实际 %v", first["position_ms"])
	}

	// 不存在的条目应 404
	rec = env.do(http.MethodPost, "/api/me/history", map[string]any{
		"entry_id": "not-exist", "position_ms": 1, "duration_ms": 1,
	}, tok)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在的条目应 404，实际 %d", rec.Code)
	}

	// 负数进度应 422
	rec = env.do(http.MethodPost, "/api/me/history", map[string]any{
		"entry_id": entry.ID, "position_ms": -1, "duration_ms": 1,
	}, tok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("负数进度应 422，实际 %d", rec.Code)
	}

	// 单条删除
	rec = env.do(http.MethodDelete, "/api/me/history/"+entry.ID, nil, tok)
	if rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("删除历史应成功，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 清空
	rec = env.do(http.MethodDelete, "/api/me/history", nil, tok)
	if rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("清空历史应成功，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestHistoryIsolatedPerUser 验证历史按用户隔离。
func TestHistoryIsolatedPerUser(t *testing.T) {
	env := newTestEnv(t)
	a := env.mkUser("u-ha", "hisA", "hisa@example.com", "user", "pass12345")
	env.mkUser("u-hb", "hisB", "hisb@example.com", "user", "pass12345")
	tokA := env.login("hisA", "pass12345")
	tokB := env.login("hisB", "pass12345")
	entry := env.mkEntry("e-hab", a.ID, "共享曲", "shared")

	if rec := env.do(http.MethodPost, "/api/me/history", map[string]any{
		"entry_id": entry.ID, "position_ms": 1000, "duration_ms": 2000,
	}, tokA); rec.Code >= 400 {
		t.Fatalf("A 上报失败: %d %s", rec.Code, rec.Body.String())
	}

	bodyB := decodeJSONBody(t, env.do(http.MethodGet, "/api/me/history", nil, tokB).Body.Bytes())
	if items, _ := bodyB["items"].([]any); len(items) != 0 {
		t.Fatalf("B 的历史应为空，实际 %v", items)
	}
}

// TestLyricsLibraryAndLinking 覆盖歌词登记、挂载、按条目取歌词、删除后摘除关联。
func TestLyricsLibraryAndLinking(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-ly", "lyowner", "ly@example.com", "user", "pass12345")
	tok := env.login("lyowner", "pass12345")

	lyricFile := env.mkFile("file-ly", "sha-ly", "lyrics", "text/plain")
	entry := env.mkEntry("e-ly", owner.ID, "带歌词", "private")

	// 登记歌词
	rec := env.do(http.MethodPost, "/api/lyrics", map[string]any{
		"file_id": lyricFile.ID, "name": "测试歌词", "visibility": "private",
	}, tok)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("登记歌词应成功，实际 %d %s", rec.Code, rec.Body.String())
	}
	lyricBody := decodeJSONBody(t, rec.Body.Bytes())
	lyricID, _ := lyricBody["id"].(string)
	if lyricID == "" {
		t.Fatalf("响应缺少歌词 id: %v", lyricBody)
	}

	// 挂到条目上
	rec = env.do(http.MethodPatch, "/api/media/entries/"+entry.ID,
		map[string]any{"lyrics_id": lyricID}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("挂歌词应 200，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 详情里应带 lyrics 对象
	body := decodeJSONBody(t, env.do(http.MethodGet, "/api/media/entries/"+entry.ID, nil, tok).Body.Bytes())
	if _, ok := body["lyrics"].(map[string]any); !ok {
		t.Fatalf("详情应包含 lyrics: %v", body)
	}

	// 歌词库列表应能看到
	listBody := decodeJSONBody(t, env.do(http.MethodGet, "/api/lyrics", nil, tok).Body.Bytes())
	if total, _ := listBody["total"].(float64); total < 1 {
		t.Fatalf("歌词库应至少 1 条: %v", listBody)
	}

	// 删除歌词登记后，条目的歌词关联应被摘除
	rec = env.do(http.MethodDelete, "/api/lyrics/"+lyricID, nil, tok)
	if rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("删除歌词应成功，实际 %d %s", rec.Code, rec.Body.String())
	}
	got, err := env.st.LyricOfEntry(context.Background(), entry.ID)
	if err == nil && got != nil {
		t.Fatalf("删除后条目不应再有歌词: %+v", got)
	}
}
