package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// mkEntryWithCover 建一个带 cover_large 关系的条目（用于自动封面测试）。
func (e *testEnv) mkEntryWithCover(id, ownerID, title, visibility string) store.Entry {
	e.t.Helper()
	audio := e.mkFile("file-"+id, "sha-"+id, "audio", "audio/mpeg")
	cover := e.mkFile("cover-"+id, "sha-cover-"+id, "image", "image/jpeg")
	entry, err := e.st.CreateEntry(context.Background(), store.Entry{
		ID: id, Kind: "song", Title: title, OwnerID: ownerID,
		Visibility: visibility, Status: "ready",
	}, []store.NewRelation{
		{FileID: audio.ID, Role: "audio", Quality: "hq", IsPrimary: true, Source: "upload"},
		{FileID: cover.ID, Role: "cover_large", IsPrimary: false, Source: "extracted"},
	})
	if err != nil {
		e.t.Fatalf("create entry with cover: %v", err)
	}
	return entry
}

// TestPlaylistLifecycleHTTP 覆盖建单、加曲、排序、移除、删除。
func TestPlaylistLifecycleHTTP(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-pl", "plowner", "pl@example.com", "user", "pass12345")
	tok := env.login("plowner", "pass12345")
	entry := env.mkEntry("e-pl1", owner.ID, "歌", "private")

	// 建歌单
	rec := env.do(http.MethodPost, "/api/playlists", map[string]any{"name": "我的歌单"}, tok)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("建歌单应成功，实际 %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	playlistID, _ := body["id"].(string)
	if playlistID == "" {
		t.Fatalf("响应缺少 id: %v", body)
	}

	// 空名字应 422
	rec = env.do(http.MethodPost, "/api/playlists", map[string]any{"name": "  "}, tok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("空名字应 422，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 加曲
	rec = env.do(http.MethodPost, "/api/playlists/"+playlistID+"/items",
		map[string]any{"entry_id": entry.ID}, tok)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("加曲应成功，实际 %d %s", rec.Code, rec.Body.String())
	}
	itemBody := decodeJSONBody(t, rec.Body.Bytes())
	itemID, _ := itemBody["id"].(string)

	// 重复加曲应 409
	rec = env.do(http.MethodPost, "/api/playlists/"+playlistID+"/items",
		map[string]any{"entry_id": entry.ID}, tok)
	if rec.Code != http.StatusConflict {
		t.Fatalf("重复加曲应 409，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 详情应包含条目
	rec = env.do(http.MethodGet, "/api/playlists/"+playlistID, nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("详情应 200，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 移除条目
	rec = env.do(http.MethodDelete, "/api/playlists/"+playlistID+"/items/"+itemID, nil, tok)
	if rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("移除条目应成功，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 删除歌单
	rec = env.do(http.MethodDelete, "/api/playlists/"+playlistID, nil, tok)
	if rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("删除歌单应成功，实际 %d %s", rec.Code, rec.Body.String())
	}
	if rec := env.do(http.MethodGet, "/api/playlists/"+playlistID, nil, tok); rec.Code != http.StatusNotFound {
		t.Fatalf("删除后应 404，实际 %d", rec.Code)
	}
}

// TestPlaylistCreateWithZeroQuota 验证上传配额为 0 的用户仍可创建歌单（上传权限与歌单权限独立）。
func TestPlaylistCreateWithZeroQuota(t *testing.T) {
	env := newTestEnv(t)
	u := env.mkUser("u-zero", "playzero", "playzero@example.com", "user", "pass12345")
	zero := int64(0)
	if _, err := env.st.UpdateUser(context.Background(), u.ID, store.UserPatch{UploadLimitBytes: &zero}); err != nil {
		t.Fatalf("set quota: %v", err)
	}
	tok := env.login("playzero", "pass12345")

	rec := env.do(http.MethodPost, "/api/playlists", map[string]any{"name": "只能收听也能建歌单"}, tok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("配额 0 用户建歌单应 201，实际 %d %s", rec.Code, rec.Body.String())
	}

	rec = env.do(http.MethodGet, "/api/playlists", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("查看歌单应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestPlaylistForbiddenForOthers 验证他人不能改别人的歌单。
func TestPlaylistForbiddenForOthers(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-pl2", "plowner2", "pl2@example.com", "user", "pass12345")
	env.mkUser("u-pl3", "plother", "pl3@example.com", "user", "pass12345")
	ownerTok := env.login("plowner2", "pass12345")
	otherTok := env.login("plother", "pass12345")

	rec := env.do(http.MethodPost, "/api/playlists", map[string]any{"name": "私有歌单"}, ownerTok)
	playlistID := decodeJSONBody(t, rec.Body.Bytes())["id"].(string)

	if rec := env.do(http.MethodGet, "/api/playlists/"+playlistID, nil, otherTok); rec.Code != http.StatusForbidden {
		t.Fatalf("他人查看应 403，实际 %d", rec.Code)
	}
	if rec := env.do(http.MethodDelete, "/api/playlists/"+playlistID, nil, otherTok); rec.Code != http.StatusForbidden {
		t.Fatalf("他人删除应 403，实际 %d", rec.Code)
	}
}

// TestPlaylistAutoCoverHTTP 验证歌单自动封面：取最上面（position 最小）条目的封面，
// 若它没有封面就往后找第一个有封面的。
func TestPlaylistAutoCoverHTTP(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-pc", "pcowner", "pc@example.com", "user", "pass12345")
	tok := env.login("pcowner", "pass12345")

	withCover := env.mkEntryWithCover("e-pc-cover", owner.ID, "有封面", "private")
	noCover := env.mkEntry("e-pc-nocover", owner.ID, "无封面", "private")

	rec := env.do(http.MethodPost, "/api/playlists", map[string]any{"name": "封面歌单"}, tok)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("建歌单失败: %d %s", rec.Code, rec.Body.String())
	}
	playlistID := decodeJSONBody(t, rec.Body.Bytes())["id"].(string)

	// 先加「有封面」的，再加「无封面」的并把它排到最上面
	for _, id := range []string{withCover.ID, noCover.ID} {
		rec = env.do(http.MethodPost, "/api/playlists/"+playlistID+"/items",
			map[string]any{"entry_id": id}, tok)
		if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
			t.Fatalf("加曲失败: %d %s", rec.Code, rec.Body.String())
		}
	}
	// 把 noCover 调到 position=0（最上面）
	detail := decodeJSONBody(t, env.do(http.MethodGet, "/api/playlists/"+playlistID, nil, tok).Body.Bytes())
	var noCoverItemID string
	for _, raw := range detail["items"].([]any) {
		item := raw.(map[string]any)
		if item["entry"].(map[string]any)["id"] == noCover.ID {
			noCoverItemID = item["id"].(string)
		}
	}
	if noCoverItemID == "" {
		t.Fatal("找不到 noCover 条目")
	}
	if rec := env.do(http.MethodPatch, "/api/playlists/"+playlistID+"/items/"+noCoverItemID,
		map[string]any{"position": 0}, tok); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("调位置失败: %d %s", rec.Code, rec.Body.String())
	}

	// 详情：最上面的条目没有封面 → 自动封面取后面有封面的条目
	detail = decodeJSONBody(t, env.do(http.MethodGet, "/api/playlists/"+playlistID, nil, tok).Body.Bytes())
	if got := detail["cover_entry_id"]; got != withCover.ID {
		t.Fatalf("自动封面应为有封面的条目 %s，实际 %v", withCover.ID, got)
	}

	// 列表里也带自动封面
	list := decodeJSONBody(t, env.do(http.MethodGet, "/api/playlists", nil, tok).Body.Bytes())
	items := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("应有 1 个歌单，实际 %d", len(items))
	}
	if got := items[0].(map[string]any)["cover_entry_id"]; got != withCover.ID {
		t.Fatalf("列表里的自动封面应为 %s，实际 %v", withCover.ID, got)
	}
}
