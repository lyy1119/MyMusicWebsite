package api

import (
	"net/http"
	"testing"
)

// TestBatchUpdateEntriesHTTP 批量设置可见性 / 允许下载，并逐条校验归属。
func TestBatchUpdateEntriesHTTP(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-bu", "buowner", "bu@example.com", "user", "pass12345")
	env.mkUser("u-bu2", "buother", "bu2@example.com", "user", "pass12345")
	tok := env.login("buowner", "pass12345")

	a := env.mkEntry("e-bu-a", owner.ID, "A", "private")
	b := env.mkEntry("e-bu-b", owner.ID, "B", "private")
	other := env.mkEntry("e-bu-other", "u-bu2", "他人", "private")

	// 参数校验
	if rec := env.do(http.MethodPost, "/api/media/entries/batch-update", map[string]any{}, tok); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("空 ids 应 422，实际 %d", rec.Code)
	}
	if rec := env.do(http.MethodPost, "/api/media/entries/batch-update", map[string]any{"ids": []string{a.ID}}, tok); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("没给任何字段应 422，实际 %d", rec.Code)
	}
	if rec := env.do(http.MethodPost, "/api/media/entries/batch-update", map[string]any{"ids": []string{a.ID}, "visibility": "public"}, tok); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("非法 visibility 应 422，实际 %d", rec.Code)
	}
	if rec := env.do(http.MethodPost, "/api/media/entries/batch-update", map[string]any{"ids": []string{a.ID}, "visibility": "global"}, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录应 401，实际 %d", rec.Code)
	}

	// 批量改可见性 + 允许下载（包含一条别人的条目，应被跳过）
	rec := env.do(http.MethodPost, "/api/media/entries/batch-update", map[string]any{
		"ids": []string{a.ID, b.ID, other.ID}, "visibility": "global", "downloadable": true,
	}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("批量更新应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	if got := int(body["updated"].(float64)); got != 2 {
		t.Fatalf("应更新 2 条，实际 %d", got)
	}
	if skipped := body["skipped"].([]any); len(skipped) != 1 {
		t.Fatalf("应跳过 1 条，实际 %v", skipped)
	}

	// 生效检查
	for _, id := range []string{a.ID, b.ID} {
		entry, err := env.st.GetEntry(t.Context(), id)
		if err != nil {
			t.Fatalf("查条目失败: %v", err)
		}
		if entry.Visibility != "global" || !entry.Downloadable {
			t.Fatalf("%s 未更新: visibility=%s downloadable=%v", id, entry.Visibility, entry.Downloadable)
		}
	}
	// 别人的条目不受影响
	otherEntry, _ := env.st.GetEntry(t.Context(), other.ID)
	if otherEntry.Visibility != "private" || otherEntry.Downloadable {
		t.Fatalf("他人条目不应被改动: %+v", otherEntry)
	}

	// 只改允许下载
	rec = env.do(http.MethodPost, "/api/media/entries/batch-update", map[string]any{
		"ids": []string{a.ID}, "downloadable": false,
	}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("只改 downloadable 应 200，实际 %d", rec.Code)
	}
	entry, _ := env.st.GetEntry(t.Context(), a.ID)
	if entry.Downloadable || entry.Visibility != "global" {
		t.Fatalf("下载应关闭且可见性保持: %+v", entry)
	}
}
