package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// mkEntry 直接落库建条目（跳过上传流程），带一条音频关联。
func (e *testEnv) mkEntry(id, ownerID, title, visibility string) store.Entry {
	e.t.Helper()
	file := e.mkFile("file-"+id, "sha-"+id, "audio", "audio/mpeg")
	entry, err := e.st.CreateEntry(context.Background(), store.Entry{
		ID: id, Kind: "song", Title: title, OwnerID: ownerID,
		Visibility: visibility, Status: "ready",
	}, []store.NewRelation{
		{FileID: file.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"},
	})
	if err != nil {
		e.t.Fatalf("create entry: %v", err)
	}
	return entry
}

// TestEntryVisibilityOverHTTP 验证各角色对私有/共享/公开条目的读权限。
func TestEntryVisibilityOverHTTP(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-own", "owner1", "own1@example.com", "user", "pass12345")
	env.mkUser("u-vis", "viewer1", "view1@example.com", "user", "pass12345")
	ownerTok := env.login("owner1", "pass12345")
	viewerTok := env.login("viewer1", "pass12345")

	privateEntry := env.mkEntry("e-private", owner.ID, "私有", "private")
	sharedEntry := env.mkEntry("e-shared", owner.ID, "共享", "shared")
	globalEntry := env.mkEntry("e-global", owner.ID, "公开", "global")

	cases := []struct {
		name   string
		entry  store.Entry
		token  string
		status int
	}{
		{"所有者读私有", privateEntry, ownerTok, http.StatusOK},
		{"他人读私有", privateEntry, viewerTok, http.StatusForbidden},
		{"游客读私有", privateEntry, "", http.StatusUnauthorized},
		{"他人读共享", sharedEntry, viewerTok, http.StatusOK},
		{"游客读共享", sharedEntry, "", http.StatusUnauthorized},
		{"他人读公开", globalEntry, viewerTok, http.StatusOK},
		{"游客读公开", globalEntry, "", http.StatusOK},
	}
	for _, c := range cases {
		rec := env.do(http.MethodGet, "/api/media/entries/"+c.entry.ID, nil, c.token)
		if rec.Code != c.status {
			t.Fatalf("%s: 期望 %d，实际 %d %s", c.name, c.status, rec.Code, rec.Body.String())
		}
	}
}

// TestEntryUpdatePermissions 验证只有所有者/管理员能改可见性。
func TestEntryUpdatePermissions(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-own2", "owner2", "own2@example.com", "user", "pass12345")
	env.mkUser("u-other2", "other2", "other2@example.com", "user", "pass12345")
	env.mkUser("u-adm2", "adm2", "adm2@example.com", "admin", "pass12345")
	ownerTok := env.login("owner2", "pass12345")
	otherTok := env.login("other2", "pass12345")
	adminTok := env.login("adm2", "pass12345")

	entry := env.mkEntry("e-upd", owner.ID, "原标题", "private")

	// 他人不能改
	rec := env.do(http.MethodPatch, "/api/media/entries/"+entry.ID,
		map[string]any{"visibility": "global"}, otherTok)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("他人修改应 403，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 所有者可以改
	rec = env.do(http.MethodPatch, "/api/media/entries/"+entry.ID,
		map[string]any{"visibility": "global", "title": "新标题"}, ownerTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("所有者修改应 200，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 管理员也可以改
	rec = env.do(http.MethodPatch, "/api/media/entries/"+entry.ID,
		map[string]any{"visibility": "shared"}, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("管理员修改应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestBatchDeleteEntriesHTTP 验证批量删除的权限校验与 skipped 语义。
func TestBatchDeleteEntriesHTTP(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-bd", "bdowner", "bd@example.com", "user", "pass12345")
	env.mkUser("u-bd2", "bdother", "bd2@example.com", "user", "pass12345")
	third := env.mkUser("u-bd3", "bdthird", "bd3@example.com", "user", "pass12345")
	ownerTok := env.login("bdowner", "pass12345")
	otherTok := env.login("bdother", "pass12345")

	// owner 建了 3 条，另一用户建了 1 条
	e1 := env.mkEntry("e-bd1", owner.ID, "A", "private")
	e2 := env.mkEntry("e-bd2", owner.ID, "B", "private")
	env.mkEntry("e-bd3", owner.ID, "C", "private")
	foreign := env.mkEntry("e-bd4", third.ID, "D", "private")

	// 他人尝试删除：全部跳过
	rec := env.do(http.MethodPost, "/api/media/entries/batch-delete",
		map[string]any{"ids": []string{e1.ID, foreign.ID}}, otherTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("应返回 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	if body["deleted"].(float64) != 0 {
		t.Fatalf("他人不应删除任何条目: %v", body)
	}
	if len(body["skipped"].([]any)) != 2 {
		t.Fatalf("两条都应被跳过: %v", body)
	}

	// 所有者删除自己的两条 + 一条不存在的
	rec = env.do(http.MethodPost, "/api/media/entries/batch-delete",
		map[string]any{"ids": []string{e1.ID, e2.ID, "00000000-0000-0000-0000-000000000000"}}, ownerTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("应返回 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	body = decodeJSONBody(t, rec.Body.Bytes())
	if body["deleted"].(float64) != 2 {
		t.Fatalf("应删除 2 条: %v", body)
	}
	skipped, _ := body["skipped"].([]any)
	if len(skipped) != 1 {
		t.Fatalf("应跳过 1 条: %v", body)
	}

	// 已删除条目查不到
	if rec := env.do(http.MethodGet, "/api/media/entries/"+e1.ID, nil, ownerTok); rec.Code != http.StatusNotFound {
		t.Fatalf("已删除条目应 404，实际 %d", rec.Code)
	}

	// 空 ids 应 422
	rec = env.do(http.MethodPost, "/api/media/entries/batch-delete", map[string]any{"ids": []string{}}, ownerTok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("空 ids 应 422，实际 %d", rec.Code)
	}

	// 超过 200 条应 422
	big := make([]string, 201)
	for i := range big {
		big[i] = "id"
	}
	rec = env.do(http.MethodPost, "/api/media/entries/batch-delete", map[string]any{"ids": big}, ownerTok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("超过 200 条应 422，实际 %d", rec.Code)
	}
}

// TestEntryListVisibility 验证列表按可见性过滤。
func TestEntryListVisibility(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-ls", "lsowner", "ls@example.com", "user", "pass12345")
	env.mkUser("u-ls2", "lsviewer", "ls2@example.com", "user", "pass12345")
	viewerTok := env.login("lsviewer", "pass12345")

	env.mkEntry("e-ls1", owner.ID, "私有", "private")
	env.mkEntry("e-ls2", owner.ID, "共享", "shared")
	env.mkEntry("e-ls3", owner.ID, "公开", "global")

	rec := env.do(http.MethodGet, "/api/media/entries?page_size=50", nil, viewerTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("列表应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	if body["total"].(float64) != 2 {
		t.Fatalf("他人应只看到 2 条（共享+公开）: %v", body["total"])
	}
}
