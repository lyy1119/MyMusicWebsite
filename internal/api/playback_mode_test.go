package api

import "testing"

func TestSitePlaybackMode(t *testing.T) {
	env := legacySong(t)
	env.mkUser("admin", "manager", "manager@example.org", "admin", "pass12345")
	admin := env.login("manager", "pass12345")
	owner := env.login("listener", "pass12345")
	for _, id := range []string{"manifest", "data"} {
		f := env.mkFile(id, "sha-"+id, "other", "application/octet-stream")
		if err := writeMediaFile(env, f.StoragePath, 1024); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.st.PublishStream(t.Context(), "song", "old", "data", "manifest"); err != nil {
		t.Fatal(err)
	}

	const settings = "/api/admin/settings"
	const path = "/api/media/entries/song"
	patch := func(token string, value any, want int) {
		t.Helper()
		rec := env.do("PATCH", settings, map[string]any{"hls_enabled": value}, token)
		if rec.Code != want {
			t.Fatalf("保存失败 %d %s", rec.Code, rec.Body.String())
		}
	}
	check := func(enabled bool) {
		t.Helper()
		saved := decodeJSONBody(t, env.do("GET", settings, nil, admin).Body.Bytes())
		if saved["hls_enabled"] != enabled || saved["stream_limit_enabled"] != true {
			t.Fatalf("设置意外变化 %v", saved)
		}
		for _, token := range []string{"", owner, admin} {
			entry := decodeJSONBody(t, env.do("GET", path, nil, token).Body.Bytes())
			versions, _ := entry["hls"].(map[string]any)
			if entry["hls_enabled"] != enabled || versions["audio:hq"] != "data" {
				t.Fatalf("模式或清单关联异常 %v", entry)
			}
			want := 200
			if !enabled {
				want = 404
			}
			for asset, status := range map[string]int{
				"/hls/audio/hq/data/index.m3u8": want,
				"/hls/audio/hq/data/media.m4s":  200,
				"/stream?quality=hq":            200,
				"/stream?quality=original":      403,
			} {
				if rec := env.do("GET", path+asset, nil, token); rec.Code != status {
					t.Fatalf("%s 得到 %d，预期 %d", asset, rec.Code, status)
				}
			}
		}
	}
	check(true)
	patch(owner, false, 403)
	patch(admin, "false", 422)
	check(true)
	patch(admin, false, 200)
	check(false)
	// 同一数据库上重新构建服务，确保重启不会重置站点设置。
	srv, err := New(env.srv.cfg, env.st, env.kv, env.authSvc, env.srv.mail, env.srv.log)
	if err != nil {
		t.Fatal(err)
	}
	env.handler = srv.Handler()
	check(false)
	patch(admin, true, 200)
	check(true)
}
