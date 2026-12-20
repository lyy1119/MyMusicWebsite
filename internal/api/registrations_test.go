package api

import (
	"net/http"
	"strings"
	"testing"
)

// TestRegisterFlow 覆盖：提交申请 → 管理员看到待审 → 通过 → 用户可用邮箱验证码登录。
func TestRegisterFlow(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-adm", "admin1", "admin1@example.com", "admin", "pass12345")
	adminTok := env.login("admin1", "pass12345")

	// 1) 公开提交申请（未登录）
	rec := env.do(http.MethodPost, "/api/auth/register",
		map[string]string{"handle": "newbie", "email": "Newbie@Example.com", "note": "想听歌"}, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("提交申请应 202，实际 %d %s", rec.Code, rec.Body.String())
	}
	body := decodeJSONBody(t, rec.Body.Bytes())
	if body["status"] != "pending" {
		t.Fatalf("状态应为 pending: %v", body)
	}

	// 2) 管理员待审计数 + 列表
	rec = env.do(http.MethodGet, "/api/registrations/pending", nil, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("待审计数应 200，实际 %d", rec.Code)
	}
	if n := decodeJSONBody(t, rec.Body.Bytes())["pending"].(float64); n != 1 {
		t.Fatalf("待审数应为 1，实际 %v", n)
	}
	rec = env.do(http.MethodGet, "/api/registrations?status=pending", nil, adminTok)
	list := decodeJSONBody(t, rec.Body.Bytes())
	items := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("应有 1 条待审申请，实际 %d", len(items))
	}
	regID := items[0].(map[string]any)["id"].(string)
	// 邮箱被归一成小写
	if got := items[0].(map[string]any)["email"]; got != "newbie@example.com" {
		t.Fatalf("邮箱应小写归一，实际 %v", got)
	}

	// 3) 通过 → 创建 active 用户
	rec = env.do(http.MethodPost, "/api/registrations/"+regID+"/approve", nil, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("通过申请应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	created := decodeJSONBody(t, rec.Body.Bytes())["user"].(map[string]any)
	if created["status"] != "active" || created["role"] != "user" {
		t.Fatalf("新用户应为 active/user: %v", created)
	}

	// 4) 重复审阅应冲突
	if rec := env.do(http.MethodPost, "/api/registrations/"+regID+"/approve", nil, adminTok); rec.Code != http.StatusConflict {
		t.Fatalf("重复通过应 409，实际 %d", rec.Code)
	}

	// 5) 新用户可以用邮箱验证码登录（SMTP 未配置 → 验证码在日志里，这里直接走服务生成）
	code, err := env.authSvc.SendCode(t.Context(), "newbie@example.com", "login")
	if err != nil {
		t.Fatalf("生成验证码失败: %v", err)
	}
	rec = env.do(http.MethodPost, "/api/auth/login",
		map[string]string{"type": "email_code", "identity": "newbie@example.com", "credential": code}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("验证码登录应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestRegisterReject 覆盖拒绝流程与拒绝理由。
func TestRegisterReject(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-adm2", "admin2", "admin2@example.com", "admin", "pass12345")
	adminTok := env.login("admin2", "pass12345")

	rec := env.do(http.MethodPost, "/api/auth/register",
		map[string]string{"handle": "rejected_user", "email": "rej@example.com"}, "")
	regID := decodeJSONBody(t, rec.Body.Bytes())["id"].(string)

	rec = env.do(http.MethodPost, "/api/registrations/"+regID+"/reject",
		map[string]string{"reason": "不认识的申请人"}, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("拒绝应 200，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 被拒绝的用户不存在
	if _, _, err := env.st.GetUserForLogin(t.Context(), "rej@example.com"); err == nil {
		t.Fatal("被拒绝的申请不应创建用户")
	}
	// 记录里带理由
	list := decodeJSONBody(t, env.do(http.MethodGet, "/api/registrations?status=rejected", nil, adminTok).Body.Bytes())
	item := list["items"].([]any)[0].(map[string]any)
	if item["reject_reason"] != "不认识的申请人" {
		t.Fatalf("拒绝理由应记录，实际 %v", item["reject_reason"])
	}
}

// TestRegisterValidation 覆盖校验与去重。
func TestRegisterValidation(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-taken", "takenhandle", "taken@example.com", "user", "pass12345")

	// 非法 ID / 邮箱
	rec := env.do(http.MethodPost, "/api/auth/register",
		map[string]string{"handle": "a", "email": "not-an-email"}, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("非法输入应 422，实际 %d", rec.Code)
	}

	// 已被占用的邮箱
	rec = env.do(http.MethodPost, "/api/auth/register",
		map[string]string{"handle": "brandnew", "email": "taken@example.com"}, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "邮箱已被使用") {
		t.Fatalf("占用邮箱应 409，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 已被占用的 ID
	rec = env.do(http.MethodPost, "/api/auth/register",
		map[string]string{"handle": "takenhandle", "email": "other@example.com"}, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ID 已被占用") {
		t.Fatalf("占用 ID 应 409，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 重复提交同一申请 → 409
	first := env.do(http.MethodPost, "/api/auth/register",
		map[string]string{"handle": "dupone", "email": "dup@example.com"}, "")
	if first.Code != http.StatusAccepted {
		t.Fatalf("首次提交应 202，实际 %d", first.Code)
	}
	again := env.do(http.MethodPost, "/api/auth/register",
		map[string]string{"handle": "duptwo", "email": "dup@example.com"}, "")
	if again.Code != http.StatusConflict {
		t.Fatalf("重复邮箱应 409，实际 %d %s", again.Code, again.Body.String())
	}

	// 非管理员不能看待审列表
	if rec := env.do(http.MethodGet, "/api/registrations", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录查看申请应 401，实际 %d", rec.Code)
	}
	tok := env.login("takenhandle", "pass12345")
	if rec := env.do(http.MethodGet, "/api/registrations", nil, tok); rec.Code != http.StatusForbidden {
		t.Fatalf("普通用户查看申请应 403，实际 %d", rec.Code)
	}
}

// TestAdminCreateUserWithPassword 验证管理员创建账号时可直接设置密码。
func TestAdminCreateUserWithPassword(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-adm3", "admin3", "admin3@example.com", "admin", "pass12345")
	adminTok := env.login("admin3", "pass12345")

	rec := env.do(http.MethodPost, "/api/users", map[string]any{
		"handle": "withpass", "email": "withpass@example.com",
		"role": "user", "password": "secret12345",
	}, adminTok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建用户应 201，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 设了密码就能用密码登录
	rec = env.do(http.MethodPost, "/api/auth/login",
		map[string]string{"type": "password", "identity": "withpass", "credential": "secret12345"}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("密码登录应 200，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 密码过短 → 422
	rec = env.do(http.MethodPost, "/api/users", map[string]any{
		"handle": "shortpass", "email": "short@example.com", "password": "123",
	}, adminTok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("短密码应 422，实际 %d", rec.Code)
	}
}

// TestChangeEmail 验证用户自助改邮箱与管理员改邮箱。
func TestChangeEmail(t *testing.T) {
	env := newTestEnv(t)
	owner := env.mkUser("u-mail", "mailuser", "old@example.com", "user", "pass12345")
	tok := env.login("mailuser", "pass12345")
	env.mkUser("u-adm4", "admin4", "admin4@example.com", "admin", "pass12345")
	adminTok := env.login("admin4", "pass12345")
	env.mkUser("u-other", "otheruser", "taken@example.com", "user", "pass12345")

	// 用户自己改
	rec := env.do(http.MethodPatch, "/api/me", map[string]string{"email": "New-Mail@Example.com"}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("改邮箱应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeJSONBody(t, rec.Body.Bytes())["email"]; got != "new-mail@example.com" {
		t.Fatalf("邮箱应小写归一，实际 %v", got)
	}
	// 新邮箱可登录（验证码路径），旧邮箱不再是本人
	if _, _, err := env.st.GetUserForLogin(t.Context(), "new-mail@example.com"); err != nil {
		t.Fatalf("新邮箱应能登录: %v", err)
	}

	// 改成别人已用的邮箱 → 409
	if rec := env.do(http.MethodPatch, "/api/me", map[string]string{"email": "taken@example.com"}, tok); rec.Code != http.StatusConflict {
		t.Fatalf("占用邮箱应 409，实际 %d", rec.Code)
	}

	// 管理员改别人
	rec = env.do(http.MethodPatch, "/api/users/"+owner.ID, map[string]string{"email": "byadmin@example.com"}, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("管理员改邮箱应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeJSONBody(t, rec.Body.Bytes())["email"]; got != "byadmin@example.com" {
		t.Fatalf("管理员改邮箱未生效: %v", got)
	}
}

// TestRegistrationClosedSetting 后台关闭「开放注册」后，公开注册接口应拒绝。
func TestRegistrationClosedSettingHTTP(t *testing.T) {
	env := newTestEnv(t)
	if _, err := env.st.UpdateSettings(t.Context(), map[string]any{"registration_open": false}, ""); err != nil {
		t.Fatalf("关闭注册开关失败: %v", err)
	}
	rec := env.do(http.MethodPost, "/api/auth/register",
		map[string]any{"handle": "closeduser", "email": "closed@example.com"}, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("关闭注册时应 403，实际 %d %s", rec.Code, rec.Body.String())
	}

	// 重新打开后可提交
	if _, err := env.st.UpdateSettings(t.Context(), map[string]any{"registration_open": true}, ""); err != nil {
		t.Fatalf("打开注册开关失败: %v", err)
	}
	rec = env.do(http.MethodPost, "/api/auth/register",
		map[string]any{"handle": "closeduser", "email": "closed@example.com"}, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("打开注册后应 202，实际 %d %s", rec.Code, rec.Body.String())
	}
}
