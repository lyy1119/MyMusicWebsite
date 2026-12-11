package store

import (
	"context"
	"testing"
)

func TestPreferencesDefaults(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	if _, err := st.CreateUser(ctx, User{
		ID: "u-pref", Handle: "pref", Email: "pref@x.cn", Role: "user", Status: "active",
		UploadLimitBytes: -1,
	}, ""); err != nil {
		t.Fatalf("create user: %v", err)
	}

	prefs, err := st.GetPreferences(ctx, "u-pref")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	def := DefaultPreferences()
	if prefs != def {
		t.Fatalf("默认偏好不符: %+v，期望 %+v", prefs, def)
	}
}

func TestPreferencesUpdate(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	if _, err := st.CreateUser(ctx, User{
		ID: "u-pref2", Handle: "pref2", Email: "pref2@x.cn", Role: "user", Status: "active",
		UploadLimitBytes: -1,
	}, ""); err != nil {
		t.Fatalf("create user: %v", err)
	}

	dock := StyleDock
	prefs, err := st.UpdatePreferences(ctx, "u-pref2", PreferencesPatch{NavStyle: &dock})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if prefs.NavStyle != StyleDock {
		t.Fatalf("nav_style 未写入: %+v", prefs)
	}
	// 未传的字段保持原值
	if prefs.PlayerStyle != StyleClassic {
		t.Fatalf("player_style 应保持默认: %+v", prefs)
	}

	dock2 := StyleDock
	scheme := "light"
	prefs, err = st.UpdatePreferences(ctx, "u-pref2", PreferencesPatch{
		PlayerStyle: &dock2, ColorScheme: &scheme,
	})
	if err != nil {
		t.Fatalf("update2: %v", err)
	}
	if prefs.PlayerStyle != StyleDock || prefs.ColorScheme != "light" {
		t.Fatalf("二次更新不符: %+v", prefs)
	}
	// nav_style 应被保留
	if prefs.NavStyle != StyleDock {
		t.Fatalf("nav_style 应保留: %+v", prefs)
	}

	// 重新读取应一致
	again, err := st.GetPreferences(ctx, "u-pref2")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if again != prefs {
		t.Fatalf("读回不一致: %+v vs %+v", again, prefs)
	}
}

func TestPreferencesIsolatedPerUser(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	for _, id := range []string{"u-pa", "u-pb"} {
		if _, err := st.CreateUser(ctx, User{
			ID: id, Handle: "h" + id, Email: id + "@x.cn", Role: "user", Status: "active",
			UploadLimitBytes: -1,
		}, ""); err != nil {
			t.Fatalf("create user %s: %v", id, err)
		}
	}

	dock := StyleDock
	if _, err := st.UpdatePreferences(ctx, "u-pa", PreferencesPatch{NavStyle: &dock}); err != nil {
		t.Fatalf("update: %v", err)
	}

	other, err := st.GetPreferences(ctx, "u-pb")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if other.NavStyle != StyleClassic {
		t.Fatalf("偏好不应串号: %+v", other)
	}
}

func TestPreferencesAccent(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	if _, err := st.CreateUser(ctx, User{
		ID: "u-acc", Handle: "acc", Email: "acc@x.cn", Role: "user", Status: "active",
		UploadLimitBytes: -1,
	}, ""); err != nil {
		t.Fatalf("create user: %v", err)
	}

	prefs, err := st.GetPreferences(ctx, "u-acc")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if prefs.Accent != "" {
		t.Fatalf("默认主题色应为空，实际 %q", prefs.Accent)
	}

	color := "#12b886"
	if _, err := st.UpdatePreferences(ctx, "u-acc", PreferencesPatch{Accent: &color}); err != nil {
		t.Fatalf("update: %v", err)
	}
	again, err := st.GetPreferences(ctx, "u-acc")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if again.Accent != color {
		t.Fatalf("主题色未持久化: %q", again.Accent)
	}
	// 其它偏好不应被覆盖
	if again.NavStyle != StyleClassic || again.ColorScheme != "dark" {
		t.Fatalf("其它偏好被误改: %+v", again)
	}

	// 空串表示恢复默认
	empty := ""
	if _, err := st.UpdatePreferences(ctx, "u-acc", PreferencesPatch{Accent: &empty}); err != nil {
		t.Fatalf("reset: %v", err)
	}
	again, _ = st.GetPreferences(ctx, "u-acc")
	if again.Accent != "" {
		t.Fatalf("恢复默认失败: %q", again.Accent)
	}
}

func TestPreferencesCoverBackground(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	if _, err := st.CreateUser(ctx, User{
		ID: "u-bg", Handle: "bguser", Email: "bg@x.cn", Role: "user", Status: "active",
		UploadLimitBytes: -1,
	}, ""); err != nil {
		t.Fatalf("create user: %v", err)
	}

	// 默认：关闭，但两个作用域为 true、模糊 40
	prefs, err := st.GetPreferences(ctx, "u-bg")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if prefs.CoverBackground {
		t.Fatal("默认应关闭封面背景")
	}
	if !prefs.CoverBackgroundSongs || !prefs.CoverBackgroundMV {
		t.Fatalf("默认两个作用域都应为 true: %+v", prefs)
	}
	if prefs.CoverBackgroundBlur != CoverBlurDefault {
		t.Fatalf("默认模糊应为 %d，实际 %d", CoverBlurDefault, prefs.CoverBackgroundBlur)
	}

	// 打开并按需关闭 MV、调整模糊
	on, off, blur := true, false, 24
	got, err := st.UpdatePreferences(ctx, "u-bg", PreferencesPatch{
		CoverBackground: &on, CoverBackgroundMV: &off, CoverBackgroundBlur: &blur,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !got.CoverBackground || got.CoverBackgroundMV || got.CoverBackgroundBlur != 24 {
		t.Fatalf("更新结果不符: %+v", got)
	}
	// 未传的字段保持
	if !got.CoverBackgroundSongs {
		t.Fatalf("歌曲作用域应保持 true: %+v", got)
	}

	// 重新读取应一致
	again, err := st.GetPreferences(ctx, "u-bg")
	if err != nil {
		t.Fatalf("get again: %v", err)
	}
	if again != got {
		t.Fatalf("读回不一致: %+v vs %+v", again, got)
	}
}
