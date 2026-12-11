package api

import (
	"net/http"
	"testing"
)

// TestPreferencesHTTP 验证界面样式偏好的读写与校验。
func TestPreferencesHTTP(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-pf", "prefuser", "pf@example.com", "user", "pass12345")
	tok := env.login("prefuser", "pass12345")

	// 默认值：导航与播放组件都是 classic
	body := decodeJSONBody(t, env.do(http.MethodGet, "/api/me", nil, tok).Body.Bytes())
	prefs, ok := body["preferences"].(map[string]any)
	if !ok {
		t.Fatalf("响应缺少 preferences: %v", body)
	}
	if prefs["nav_style"] != "classic" || prefs["player_style"] != "classic" {
		t.Fatalf("默认样式应为 classic: %v", prefs)
	}

	// 切到 dock
	rec := env.do(http.MethodPatch, "/api/me", map[string]any{
		"nav_style": "dock", "player_style": "dock",
	}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("更新样式应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	body = decodeJSONBody(t, rec.Body.Bytes())
	prefs = body["preferences"].(map[string]any)
	if prefs["nav_style"] != "dock" || prefs["player_style"] != "dock" {
		t.Fatalf("样式未更新: %v", prefs)
	}

	// 重新拉取应保持
	body = decodeJSONBody(t, env.do(http.MethodGet, "/api/me", nil, tok).Body.Bytes())
	prefs = body["preferences"].(map[string]any)
	if prefs["nav_style"] != "dock" {
		t.Fatalf("偏好未持久化: %v", prefs)
	}

	// 只改一个字段，另一个保持
	rec = env.do(http.MethodPatch, "/api/me", map[string]any{"player_style": "classic"}, tok)
	prefs = decodeJSONBody(t, rec.Body.Bytes())["preferences"].(map[string]any)
	if prefs["player_style"] != "classic" || prefs["nav_style"] != "dock" {
		t.Fatalf("字段应独立更新: %v", prefs)
	}

	// 非法取值应 422
	for _, payload := range []map[string]any{
		{"nav_style": "sidebar"},
		{"player_style": "floating"},
		{"color_scheme": "rainbow"},
	} {
		rec := env.do(http.MethodPatch, "/api/me", payload, tok)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("非法取值 %v 应 422，实际 %d %s", payload, rec.Code, rec.Body.String())
		}
	}

	// 主题偏好也应真正保存
	rec = env.do(http.MethodPatch, "/api/me", map[string]any{"color_scheme": "light"}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("改主题应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	prefs = decodeJSONBody(t, rec.Body.Bytes())["preferences"].(map[string]any)
	if prefs["color_scheme"] != "light" {
		t.Fatalf("主题未保存: %v", prefs)
	}
}

// TestAccentPreferenceHTTP 验证主题色的读写与格式校验。
func TestAccentPreferenceHTTP(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-ac", "accuser", "ac@example.com", "user", "pass12345")
	tok := env.login("accuser", "pass12345")

	body := decodeJSONBody(t, env.do(http.MethodGet, "/api/me", nil, tok).Body.Bytes())
	prefs := body["preferences"].(map[string]any)
	if prefs["accent"] != "" {
		t.Fatalf("默认主题色应为空: %v", prefs["accent"])
	}

	rec := env.do(http.MethodPatch, "/api/me", map[string]any{"accent": "#3d5afe"}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("设置主题色应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	prefs = decodeJSONBody(t, rec.Body.Bytes())["preferences"].(map[string]any)
	if prefs["accent"] != "#3d5afe" {
		t.Fatalf("主题色未生效: %v", prefs)
	}

	// 重新拉取保持
	prefs = decodeJSONBody(t, env.do(http.MethodGet, "/api/me", nil, tok).Body.Bytes())["preferences"].(map[string]any)
	if prefs["accent"] != "#3d5afe" {
		t.Fatalf("主题色未持久化: %v", prefs)
	}

	// 非法格式
	for _, bad := range []string{"red", "#fff", "#12345", "javascript:alert(1)", "rgb(1,2,3)"} {
		rec := env.do(http.MethodPatch, "/api/me", map[string]any{"accent": bad}, tok)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("非法颜色 %q 应 422，实际 %d", bad, rec.Code)
		}
	}

	// 空串恢复默认
	rec = env.do(http.MethodPatch, "/api/me", map[string]any{"accent": ""}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("重置应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	prefs = decodeJSONBody(t, rec.Body.Bytes())["preferences"].(map[string]any)
	if prefs["accent"] != "" {
		t.Fatalf("重置失败: %v", prefs)
	}
}

// TestCoverBackgroundPreferencesHTTP 验证封面背景偏好的读写与校验。
func TestCoverBackgroundPreferencesHTTP(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-cbg", "cbguser", "cbg@example.com", "user", "pass12345")
	tok := env.login("cbguser", "pass12345")

	prefs := decodeJSONBody(t, env.do(http.MethodGet, "/api/me", nil, tok).Body.Bytes())["preferences"].(map[string]any)
	if prefs["cover_background"] != false {
		t.Fatalf("默认应关闭: %v", prefs)
	}
	if prefs["cover_background_blur"].(float64) != 40 {
		t.Fatalf("默认模糊应为 40: %v", prefs["cover_background_blur"])
	}

	rec := env.do(http.MethodPatch, "/api/me", map[string]any{
		"cover_background":       true,
		"cover_background_songs": true,
		"cover_background_mv":    false,
		"cover_background_blur":  55,
	}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("更新应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	prefs = decodeJSONBody(t, rec.Body.Bytes())["preferences"].(map[string]any)
	if prefs["cover_background"] != true || prefs["cover_background_mv"] != false ||
		prefs["cover_background_blur"].(float64) != 55 {
		t.Fatalf("偏好未更新: %v", prefs)
	}

	// 重新拉取保持
	prefs = decodeJSONBody(t, env.do(http.MethodGet, "/api/me", nil, tok).Body.Bytes())["preferences"].(map[string]any)
	if prefs["cover_background_blur"].(float64) != 55 {
		t.Fatalf("未持久化: %v", prefs)
	}

	// 越界模糊值应 422
	for _, bad := range []int{-1, 81} {
		rec := env.do(http.MethodPatch, "/api/me", map[string]any{"cover_background_blur": bad}, tok)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("模糊值 %d 应 422，实际 %d", bad, rec.Code)
		}
	}
}

// TestVolumePreferenceHTTP 验证音量偏好读写与取值范围校验。
func TestVolumePreferenceHTTP(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-vol", "voluser", "vol@example.com", "user", "pass12345")
	tok := env.login("voluser", "pass12345")

	prefs := decodeJSONBody(t, env.do(http.MethodGet, "/api/me", nil, tok).Body.Bytes())["preferences"].(map[string]any)
	if prefs["volume"].(float64) != 100 {
		t.Fatalf("默认音量应为 100，实际 %v", prefs["volume"])
	}

	rec := env.do(http.MethodPatch, "/api/me", map[string]any{"volume": 45}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("更新音量应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	prefs = decodeJSONBody(t, rec.Body.Bytes())["preferences"].(map[string]any)
	if prefs["volume"].(float64) != 45 {
		t.Fatalf("音量应更新为 45，实际 %v", prefs["volume"])
	}

	// 重新拉取应持久化
	prefs = decodeJSONBody(t, env.do(http.MethodGet, "/api/me", nil, tok).Body.Bytes())["preferences"].(map[string]any)
	if prefs["volume"].(float64) != 45 {
		t.Fatalf("音量未持久化: %v", prefs["volume"])
	}

	// 静音（0）是合法值
	if rec := env.do(http.MethodPatch, "/api/me", map[string]any{"volume": 0}, tok); rec.Code != http.StatusOK {
		t.Fatalf("音量 0 应允许，实际 %d", rec.Code)
	}

	// 越界应 422
	for _, bad := range []int{-1, 101} {
		rec := env.do(http.MethodPatch, "/api/me", map[string]any{"volume": bad}, tok)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("音量 %d 应 422，实际 %d", bad, rec.Code)
		}
	}
}
