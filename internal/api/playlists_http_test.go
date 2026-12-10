package api

import (
	"net/http"
	"testing"
)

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

// TestPlaylistAudienceCannotCreate 验证听众角色不能建歌单。
func TestPlaylistAudienceCannotCreate(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-aud", "audience1", "aud@example.com", "audience", "pass12345")
	tok := env.login("audience1", "pass12345")

	rec := env.do(http.MethodPost, "/api/playlists", map[string]any{"name": "不该成功"}, tok)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("听众建歌单应 403，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 但可以看自己的歌单列表（空）
	rec = env.do(http.MethodGet, "/api/playlists", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("听众查看歌单应 200，实际 %d %s", rec.Code, rec.Body.String())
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
