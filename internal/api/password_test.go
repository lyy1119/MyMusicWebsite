package api

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// sendPasswordCode 直接用 auth 服务发码（跳过 60 秒限流，便于连续测试）。
func (e *testEnv) sendPasswordCode(email string) string {
	e.t.Helper()
	ctx := context.Background()
	// 清掉限流键，模拟「用户等待后重新获取」
	if err := e.kv.Del(ctx, "auth:code:ratelimit:"+email); err != nil {
		e.t.Fatalf("清限流: %v", err)
	}
	code, err := e.authSvc.SendCode(ctx, email, "password_change")
	if err != nil {
		e.t.Fatalf("发验证码: %v", err)
	}
	return code
}

// TestSetPasswordFlow 覆盖「无密码 → 设置 → 用密码登录 → 删除密码」全流程。
func TestSetPasswordFlow(t *testing.T) {
	env := newTestEnv(t)
	// 未设置密码的账号（管理员手动创建后就是这种状态）
	env.mkUser("u-pw", "pwuser", "pw@example.com", "user", "")
	// 用一个有密码的账号登录，拿到可用的 access token
	env.mkUser("u-admin", "root", "root@example.com", "admin", "rootpass123")
	token := env.login("root", "rootpass123")

	// 无验证码
	rec := env.do(http.MethodPost, "/api/me/password", map[string]string{
		"code": "", "new_password": "newpass123",
	}, token)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("无验证码应 422，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 错误验证码
	rec = env.do(http.MethodPost, "/api/me/password", map[string]string{
		"code": "000000", "new_password": "newpass123",
	}, token)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("错误验证码应 401，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 密码太短
	code := env.sendPasswordCode("root@example.com")
	rec = env.do(http.MethodPost, "/api/me/password", map[string]string{
		"code": code, "new_password": "short",
	}, token)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("密码过短应 422，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 正常设置
	code = env.sendPasswordCode("root@example.com")
	rec = env.do(http.MethodPost, "/api/me/password", map[string]string{
		"code": code, "new_password": "brandnew456",
	}, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("设置密码应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if body := decodeJSONBody(t, rec.Body.Bytes()); body["has_password"] != true {
		t.Fatalf("应返回 has_password=true: %v", body)
	}

	// 新密码可登录、旧密码不可登录
	if rec := env.do(http.MethodPost, "/api/auth/login", map[string]string{
		"type": "password", "identity": "root", "credential": "brandnew456",
	}, ""); rec.Code != http.StatusOK {
		t.Fatalf("新密码应能登录，实际 %d %s", rec.Code, rec.Body.String())
	}
	if rec := env.do(http.MethodPost, "/api/auth/login", map[string]string{
		"type": "password", "identity": "root", "credential": "rootpass123",
	}, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("旧密码应失效，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 删除密码（空字符串）
	code = env.sendPasswordCode("root@example.com")
	rec = env.do(http.MethodPost, "/api/me/password", map[string]string{
		"code": code, "new_password": "",
	}, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("删除密码应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if body := decodeJSONBody(t, rec.Body.Bytes()); body["has_password"] != false {
		t.Fatalf("应返回 has_password=false: %v", body)
	}

	// 删除后密码登录失败，但邮箱验证码登录仍可用（此处只验证密码通道已关闭）
	if rec := env.do(http.MethodPost, "/api/auth/login", map[string]string{
		"type": "password", "identity": "root", "credential": "brandnew456",
	}, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("删除密码后密码登录应 401，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestSetPasswordRequiresAuth 验证未登录不能改密码。
func TestSetPasswordRequiresAuth(t *testing.T) {
	env := newTestEnv(t)
	rec := env.do(http.MethodPost, "/api/me/password", map[string]string{
		"code": "123456", "new_password": "whatever123",
	}, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录应 401，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestMeExposesHasPassword 验证 /api/me 暴露密码状态，前端据此显示按钮文案。
func TestMeExposesHasPassword(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-me", "meuser", "me@example.com", "user", "mypass12345")

	tok := env.login("meuser", "mypass12345")
	rec := env.do(http.MethodGet, "/api/me", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/me 应 200，实际 %d", rec.Code)
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	if body["has_password"] != true {
		t.Fatalf("has_password 应为 true: %v", body)
	}
	if _, ok := body["quota"].(map[string]any); !ok {
		t.Fatalf("响应应包含 quota: %v", body)
	}
}

// TestRequestCodeLogsWhenSMTPDisabled 验证 SMTP 未配置时，验证码确实写进日志，
// 且未知邮箱也会留痕（避免运维在日志里什么都看不到）。
func TestRequestCodeLogsWhenSMTPDisabled(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-code", "codeuser", "code@example.com", "user", "pass12345")

	// 测试环境里 logger 的级别是 Error，这里单独挂一个 Debug 级别的 buffer 来抓日志
	var buf bytes.Buffer
	env.srv.log = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	rec := env.do(http.MethodPost, "/api/auth/request-code",
		map[string]string{"email": "code@example.com", "purpose": "login"}, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("请求验证码应 202，实际 %d %s", rec.Code, rec.Body.String())
	}
	logged := buf.String()
	if !strings.Contains(logged, "验证码仅打印到日志") {
		t.Fatalf("日志里应有「验证码仅打印到日志」，实际：%s", logged)
	}
	// 日志中必须带有 6 位数字验证码
	if !regexp.MustCompile(`code=\d{6}`).MatchString(logged) {
		t.Fatalf("日志里应有 code=<6 位数字>，实际：%s", logged)
	}

	// 未知邮箱：返回 202 且留一行日志（不生成验证码）
	buf.Reset()
	rec = env.do(http.MethodPost, "/api/auth/request-code",
		map[string]string{"email": "nobody@example.com", "purpose": "login"}, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("未知邮箱也应 202，实际 %d", rec.Code)
	}
	if !strings.Contains(buf.String(), "没有对应账号") {
		t.Fatalf("未知邮箱应留痕，实际日志：%s", buf.String())
	}
	if regexp.MustCompile(`code=\d{6}`).MatchString(buf.String()) {
		t.Fatalf("未知邮箱不应生成验证码：%s", buf.String())
	}
}

// TestPasswordChangeLockedPerUser 验证管理员可以针对单个账号禁止改密码。
func TestPasswordChangeLockedPerUser(t *testing.T) {
	env := newTestEnv(t)
	locked := env.mkUser("u-lock", "lockuser", "lock@example.com", "user", "pass12345")
	lockTok := env.login("lockuser", "pass12345")
	env.mkUser("u-free", "freeuser", "free@example.com", "user", "pass12345")
	freeTok := env.login("freeuser", "pass12345")
	env.mkUser("u-adm5", "admin5", "admin5@example.com", "admin", "pass12345")
	adminTok := env.login("admin5", "pass12345")

	// 默认不锁：请求不会被 403 拦住（这里验证的是"不是被锁定拦住"）
	if rec := env.do(http.MethodPost, "/api/me/password", map[string]string{"code": "", "new_password": ""}, lockTok); rec.Code == http.StatusForbidden {
		t.Fatalf("默认不应被锁定，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 管理员只锁 u-lock 一个账号
	rec := env.do(http.MethodPatch, "/api/users/"+locked.ID, map[string]any{"password_change_locked": true}, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("设置锁定应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if decodeJSONBody(t, rec.Body.Bytes())["password_change_locked"] != true {
		t.Fatal("返回的用户对象应带 password_change_locked=true")
	}

	// 被锁的账号：403
	rec = env.do(http.MethodPost, "/api/me/password", map[string]string{"code": "123456", "new_password": "newpass123"}, lockTok)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "该用户被禁止修改密码") {
		t.Fatalf("被锁账号应 403，实际 %d %s", rec.Code, rec.Body.String())
	}
	// 另一个账号不受影响
	if rec := env.do(http.MethodPost, "/api/me/password", map[string]string{"code": "", "new_password": ""}, freeTok); rec.Code == http.StatusForbidden {
		t.Fatalf("未锁定账号不应被拦，实际 %d %s", rec.Code, rec.Body.String())
	}

	// /api/me 带出该标记：被锁 true，未锁 false
	meLocked := decodeJSONBody(t, env.do(http.MethodGet, "/api/me", nil, lockTok).Body.Bytes())
	if meLocked["password_change_locked"] != true {
		t.Fatalf("被锁账号的 /api/me 应为 true，实际 %v", meLocked["password_change_locked"])
	}
	meFree := decodeJSONBody(t, env.do(http.MethodGet, "/api/me", nil, freeTok).Body.Bytes())
	if meFree["password_change_locked"] != false {
		t.Fatalf("未锁账号的 /api/me 应为 false，实际 %v", meFree["password_change_locked"])
	}

	// 解锁后恢复
	env.do(http.MethodPatch, "/api/users/"+locked.ID, map[string]any{"password_change_locked": false}, adminTok)
	if rec := env.do(http.MethodPost, "/api/me/password", map[string]string{"code": "", "new_password": ""}, lockTok); rec.Code == http.StatusForbidden {
		t.Fatalf("解锁后不应被拦，实际 %d %s", rec.Code, rec.Body.String())
	}
}
