package api

import (
	"net/http"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

func mvFixture(t *testing.T, env *testEnv, ownerID, songID string) (song store.Entry, mv1, mv2 store.Entry) {
	t.Helper()
	mk := func(id, kind string) store.Entry {
		e, err := env.st.CreateEntry(t.Context(), store.Entry{
			ID: id, Kind: kind, Title: id, OwnerID: ownerID, Visibility: "global", Status: "ready",
		}, nil)
		if err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
		return e
	}
	return mk(songID, "song"), mk("mv-a", "mv"), mk("mv-b", "mv")
}

// TestLinkMultipleMVs 验证一首歌可以挂载多个 MV，且能只删掉其中一条关系。
func TestLinkMultipleMVs(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-mv1", "mvuser1", "mv1@example.com", "user", "pass12345")
	tok := env.login("mvuser1", "pass12345")
	song, _, _ := mvFixture(t, env, owner.ID, "song-1")

	// 挂载第一个
	rec := env.do(http.MethodPost, "/api/media/entries/"+song.ID+"/mvs", map[string]string{"mv_id": "mv-a"}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("挂载 mv-a 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	view := decodeJSONBody(t, rec.Body.Bytes())
	if ids := view["linked_mv_ids"].([]any); len(ids) != 1 || ids[0] != "mv-a" {
		t.Fatalf("应有 1 个挂载：%v", view["linked_mv_ids"])
	}

	// 挂载第二个
	rec = env.do(http.MethodPost, "/api/media/entries/"+song.ID+"/mvs", map[string]string{"mv_id": "mv-b"}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("挂载 mv-b 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	view = decodeJSONBody(t, rec.Body.Bytes())
	if ids := view["linked_mv_ids"].([]any); len(ids) != 2 {
		t.Fatalf("应有 2 个挂载：%v", view["linked_mv_ids"])
	}
	if lms := view["linked_mvs"].([]any); len(lms) != 2 {
		t.Fatalf("linked_mvs 应有 2 项：%v", view["linked_mvs"])
	}

	// 重复挂载同一个 → 幂等
	if rec := env.do(http.MethodPost, "/api/media/entries/"+song.ID+"/mvs", map[string]string{"mv_id": "mv-a"}, tok); rec.Code != http.StatusOK {
		t.Fatalf("重复挂载应幂等 200，实际 %d", rec.Code)
	}

	// 详情接口也能看到
	rec = env.do(http.MethodGet, "/api/media/entries/"+song.ID, nil, tok)
	view = decodeJSONBody(t, rec.Body.Bytes())
	if ids := view["linked_mv_ids"].([]any); len(ids) != 2 {
		t.Fatalf("详情应包含 2 个挂载：%v", view["linked_mv_ids"])
	}

	// 只删掉 mv-a 这条关系
	rec = env.do(http.MethodDelete, "/api/media/entries/"+song.ID+"/mvs/mv-a", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("解除挂载应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	view = decodeJSONBody(t, rec.Body.Bytes())
	ids := view["linked_mv_ids"].([]any)
	if len(ids) != 1 || ids[0] != "mv-b" {
		t.Fatalf("删掉 mv-a 后应只剩 mv-b：%v", ids)
	}
	// MV 本身没被删除
	if _, err := env.st.GetEntry(t.Context(), "mv-a"); err != nil {
		t.Fatalf("解除挂载不应删除 MV 条目: %v", err)
	}

	// 再删一次 → 404
	if rec := env.do(http.MethodDelete, "/api/media/entries/"+song.ID+"/mvs/mv-a", nil, tok); rec.Code != http.StatusNotFound {
		t.Fatalf("重复解除应 404，实际 %d", rec.Code)
	}
}

// TestMVLinkPermissionsAndValidation 验证权限与校验。
func TestMVLinkPermissionsAndValidation(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-mv2", "mvuser2", "mv2@example.com", "user", "pass12345")
	tok := env.login("mvuser2", "pass12345")
	env.mkUser("u-mv3", "mvuser3", "mv3@example.com", "user", "pass12345")
	otherTok := env.login("mvuser3", "pass12345")
	song, _, _ := mvFixture(t, env, owner.ID, "song-2")

	// 别人不能挂载
	if rec := env.do(http.MethodPost, "/api/media/entries/"+song.ID+"/mvs", map[string]string{"mv_id": "mv-a"}, otherTok); rec.Code != http.StatusForbidden {
		t.Fatalf("他人挂载应 403，实际 %d", rec.Code)
	}
	// 未登录 401
	if rec := env.do(http.MethodPost, "/api/media/entries/"+song.ID+"/mvs", map[string]string{"mv_id": "mv-a"}, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录应 401，实际 %d", rec.Code)
	}
	// 只能挂 MV（歌曲不能挂歌曲）
	if rec := env.do(http.MethodPost, "/api/media/entries/"+song.ID+"/mvs", map[string]string{"mv_id": "song-2"}, tok); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("挂歌曲应 422，实际 %d", rec.Code)
	}
	// MV 不能拿来挂 MV（该接口只对歌曲）
	if rec := env.do(http.MethodPost, "/api/media/entries/mv-a/mvs", map[string]string{"mv_id": "mv-b"}, tok); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("对 MV 调用应 422，实际 %d", rec.Code)
	}
	// 不存在的 MV
	if rec := env.do(http.MethodPost, "/api/media/entries/"+song.ID+"/mvs", map[string]string{"mv_id": "nope"}, tok); rec.Code != http.StatusNotFound {
		t.Fatalf("不存在的 MV 应 404，实际 %d", rec.Code)
	}
}
