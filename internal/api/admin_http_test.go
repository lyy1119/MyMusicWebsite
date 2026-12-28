package api

import (
	"net/http"
	"testing"
)

// TestAdminSettingsValidation 验证站点设置的权限与取值校验。
func TestAdminSettingsValidation(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-sadm", "setadmin", "set@example.com", "admin", "pass12345")
	env.mkUser("u-susr", "setuser", "setu@example.com", "user", "pass12345")
	adminTok := env.login("setadmin", "pass12345")
	userTok := env.login("setuser", "pass12345")

	// 普通用户无权访问
	if rec := env.do(http.MethodGet, "/api/admin/settings", nil, userTok); rec.Code != http.StatusForbidden {
		t.Fatalf("普通用户读取设置应 403，实际 %d", rec.Code)
	}
	if rec := env.do(http.MethodPatch, "/api/admin/settings",
		map[string]any{"site_name": "x"}, userTok); rec.Code != http.StatusForbidden {
		t.Fatalf("普通用户修改设置应 403，实际 %d", rec.Code)
	}

	// 管理员读取
	rec := env.do(http.MethodGet, "/api/admin/settings", nil, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("管理员读取设置应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	if _, ok := body["guest_access_enabled"]; !ok {
		t.Fatalf("设置应包含 guest_access_enabled: %v", body)
	}

	// 合法修改
	rec = env.do(http.MethodPatch, "/api/admin/settings", map[string]any{
		"site_name": "新站名", "guest_access_enabled": false, "gc_retention_hours": 12,
	}, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("合法修改应 200，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 非法类型应 422
	rec = env.do(http.MethodPatch, "/api/admin/settings", map[string]any{
		"guest_access_enabled": "yes-please",
	}, adminTok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("非法布尔值应 422，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 非法歌词编码应 422
	rec = env.do(http.MethodPatch, "/api/admin/settings", map[string]any{
		"lyrics_encoding": "klingon",
	}, adminTok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("非法编码应 422，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestUserManagementHTTP 验证管理员的用户增删改与保护规则。
func TestUserManagementHTTP(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-um", "umadmin", "um@example.com", "admin", "pass12345")
	adminTok := env.login("umadmin", "pass12345")

	// 建用户
	rec := env.do(http.MethodPost, "/api/users", map[string]any{
		"handle": "newbie", "email": "newbie@example.com", "role": "user",
	}, adminTok)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("建用户应成功，实际 %d %s", rec.Code, rec.Body.String())
	}
	created := decodeJSONBody(t, rec.Body.Bytes())
	newID, _ := created["id"].(string)
	if newID == "" {
		t.Fatalf("响应缺少 id: %v", created)
	}
	if hasPwd, _ := created["has_password"].(bool); hasPwd {
		t.Fatal("新建用户不应带密码")
	}

	// 重复 handle 应 409
	rec = env.do(http.MethodPost, "/api/users", map[string]any{
		"handle": "newbie", "email": "another@example.com", "role": "user",
	}, adminTok)
	if rec.Code != http.StatusConflict {
		t.Fatalf("重复 handle 应 409，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 非法 handle 应 422
	rec = env.do(http.MethodPost, "/api/users", map[string]any{
		"handle": "a b", "email": "x@example.com", "role": "user",
	}, adminTok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("非法 handle 应 422，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 听众角色已移除：建号与改用户角色都不再接受 audience
	rec = env.do(http.MethodPost, "/api/users", map[string]any{
		"handle": "audnew", "email": "audnew@example.com", "role": "audience",
	}, adminTok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("audience 角色应 422，实际 %d %s", rec.Code, rec.Body.String())
	}
	rec = env.do(http.MethodPatch, "/api/users/"+newID, map[string]any{"role": "audience"}, adminTok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("改成 audience 应 422，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 改名与配额
	limit := int64(1024)
	rec = env.do(http.MethodPatch, "/api/users/"+newID, map[string]any{
		"display_name": "新人", "upload_limit_bytes": limit,
	}, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("修改用户应 200，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 不能把最后一个管理员降级
	rec = env.do(http.MethodPatch, "/api/users/u-um", map[string]any{"role": "user"}, adminTok)
	if rec.Code != http.StatusConflict {
		t.Fatalf("降级最后一个管理员应 409，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 删除用户
	rec = env.do(http.MethodDelete, "/api/users/"+newID, nil, adminTok)
	if rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("删除用户应成功，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestAdminStatsAndJobs 验证统计与任务列表接口可用。
func TestAdminStatsAndJobs(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-st", "stadmin", "st@example.com", "admin", "pass12345")
	tok := env.login("stadmin", "pass12345")

	rec := env.do(http.MethodGet, "/api/admin/stats", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("统计应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	if _, ok := body["users"]; !ok {
		t.Fatalf("统计应包含 users: %v", body)
	}

	if rec := env.do(http.MethodGet, "/api/admin/jobs", nil, tok); rec.Code != http.StatusOK {
		t.Fatalf("任务列表应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if rec := env.do(http.MethodGet, "/api/admin/audit-logs", nil, tok); rec.Code != http.StatusOK {
		t.Fatalf("审计日志应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestHealthAndPublicConfig 验证公开接口不需要登录。
func TestHealthAndPublicConfig(t *testing.T) {
	env := newTestEnv(t)

	rec := env.do(http.MethodGet, "/api/health", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("健康检查应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	if _, ok := body["status"]; !ok {
		t.Fatalf("健康检查缺少 status: %v", body)
	}
	deps, ok := body["dependencies"].(map[string]any)
	if !ok {
		t.Fatalf("健康检查缺少 dependencies: %v", body)
	}
	for _, key := range []string{"sqlite", "redis", "ffmpeg", "ffprobe"} {
		if _, ok := deps[key]; !ok {
			t.Fatalf("依赖状态缺少 %s: %v", key, deps)
		}
	}
	if deps["sqlite"] != "ok" {
		t.Fatalf("sqlite 状态应为 ok: %v", deps["sqlite"])
	}

	if rec := env.do(http.MethodGet, "/api/config", nil, ""); rec.Code != http.StatusOK {
		t.Fatalf("公开配置应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestUnsupportedMethodReturns405 验证路由方法限制。
func TestUnsupportedMethodReturns405(t *testing.T) {
	env := newTestEnv(t)
	if rec := env.do(http.MethodPut, "/api/media/entries/x", nil, ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("不支持的方法应 405，实际 %d", rec.Code)
	}
}

// TestAutoTranscodeSettingHTTP 验证管理后台的「自动转码」开关可以读写。
func TestAutoTranscodeSettingHTTP(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-at", "atadmin", "at@example.com", "admin", "pass12345")
	tok := env.login("atadmin", "pass12345")

	settings := decodeJSONBody(t, env.do(http.MethodGet, "/api/admin/settings", nil, tok).Body.Bytes())
	if settings["auto_transcode"] != true {
		t.Fatalf("默认应开启自动转码，实际 %v", settings["auto_transcode"])
	}

	rec := env.do(http.MethodPatch, "/api/admin/settings", map[string]any{"auto_transcode": false}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("关闭自动转码应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	settings = decodeJSONBody(t, rec.Body.Bytes())
	if settings["auto_transcode"] != false {
		t.Fatalf("关闭后应为 false，实际 %v", settings["auto_transcode"])
	}

	// 非布尔值应 422
	if rec := env.do(http.MethodPatch, "/api/admin/settings", map[string]any{"auto_transcode": "yes"}, tok); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("非法值应 422，实际 %d", rec.Code)
	}

	// 服务端 helper 读到关闭
	if env.srv.autoTranscodeEnabled(&http.Request{}) {
		t.Fatal("关闭后 autoTranscodeEnabled 应返回 false")
	}
}
