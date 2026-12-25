package api

import (
	"net/http"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// TestAudioQualityFallbackPicksHighest 验证：请求的音频档位不存在时，
// 后端回退到该条目「可用的最高码率」，而不是随便挑一条关系。
func TestAudioQualityFallbackPicksHighest(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-sq", "squser", "sq@example.com", "user", "pass12345")
	tok := env.login("squser", "pass12345")

	// 准备三档音频：hires（原始）、hq、fluent
	rels := make([]store.NewRelation, 0, 3)
	for i, q := range []string{"hires", "hq", "fluent"} {
		f := env.mkFile("f-sq-"+q, "sha-sq-"+q, "audio", "audio/flac")
		rels = append(rels, store.NewRelation{
			FileID: f.ID, Role: "audio", Quality: q, IsPrimary: i == 0, Source: "transcoded",
		})
	}
	entry, err := env.st.CreateEntry(t.Context(), store.Entry{
		ID: "e-sq", Kind: "song", Title: "音质回退", OwnerID: owner.ID,
		Visibility: "global", Status: "ready",
	}, rels)
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}

	// 直接调用选择逻辑（不落真实文件）：用 http 请求只拿到 404/200 即可判断选择的档位？
	// 这里改用「请求成功但看 X-Quality-Used 头」的方式：先把文件写出来。
	for _, q := range []string{"hires", "hq", "fluent"} {
		if err := writeMediaFile(env, "ab/f-sq-"+q, 256); err != nil {
			t.Fatalf("write media: %v", err)
		}
	}

	cases := []struct {
		quality string
		want    string
	}{
		{"hires", "hires"},
		{"hq", "hq"},
		// 不存在的档位 → 取可用最高（hires）
		{"lossless", "hires"},
		{"lossless_ogg", "hires"},
	}
	for _, c := range cases {
		rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/stream?quality="+c.quality, nil, tok)
		if rec.Code != http.StatusOK {
			t.Fatalf("quality=%s 应 200，实际 %d %s", c.quality, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("X-Quality-Used"); got != c.want {
			t.Fatalf("quality=%s 应回退到 %s，实际 %s", c.quality, c.want, got)
		}
	}

	// 白名单是严格校验：请求被关闭的档位直接 403（前端只会请求白名单内存在的档位）
	rec := env.do(http.MethodPatch, "/api/media/entries/"+entry.ID, map[string]any{
		"allowed_qualities": map[string]any{"audio": []string{"hq", "fluent"}},
	}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("设置画质白名单失败: %d %s", rec.Code, rec.Body.String())
	}
	if rec := env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/stream?quality=hires", nil, tok); rec.Code != http.StatusForbidden {
		t.Fatalf("请求被关闭的档位应 403，实际 %d", rec.Code)
	}
	rec = env.do(http.MethodGet, "/api/media/entries/"+entry.ID+"/stream?quality=hq", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("白名单内档位应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
}
