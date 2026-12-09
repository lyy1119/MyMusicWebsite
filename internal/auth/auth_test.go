package auth

import (
	"context"
	"strings"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/cache"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	kv, err := cache.New("")
	if err != nil {
		t.Fatalf("cache: %v", err)
	}
	t.Cleanup(func() { _ = kv.Close() })
	return New(kv, []byte("test-secret"), true)
}

func TestPasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("S3cret!pass")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("unexpected hash format: %s", hash)
	}
	if !VerifyPassword(hash, "S3cret!pass") {
		t.Fatal("正确密码应通过校验")
	}
	if VerifyPassword(hash, "wrong-pass") {
		t.Fatal("错误密码不应通过校验")
	}
	if VerifyPassword("garbage", "S3cret!pass") {
		t.Fatal("非法哈希不应通过校验")
	}
	// 同一密码两次哈希应不同（随机盐）
	hash2, _ := HashPassword("S3cret!pass")
	if hash == hash2 {
		t.Fatal("盐未随机化")
	}
}

func TestSendAndVerifyCode(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	code, err := svc.SendCode(ctx, "Alice@Example.com", "login")
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(code) != 6 {
		t.Fatalf("验证码应为 6 位，得到 %q", code)
	}

	if err := svc.VerifyCode(ctx, "alice@example.com", "login", "000000"); err == nil {
		t.Fatal("错误验证码应失败")
	}
	if err := svc.VerifyCode(ctx, "alice@example.com", "login", code); err != nil {
		t.Fatalf("正确验证码应通过: %v", err)
	}
	if err := svc.VerifyCode(ctx, "alice@example.com", "login", code); err == nil {
		t.Fatal("验证码应一次性消费")
	}
}

func TestSendCodeRateLimit(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	if _, err := svc.SendCode(ctx, "bob@example.com", "login"); err != nil {
		t.Fatalf("first send: %v", err)
	}
	if _, err := svc.SendCode(ctx, "bob@example.com", "login"); err != ErrRateLimited {
		t.Fatalf("60 秒内再次发送应被限流，得到 %v", err)
	}
}

func TestIssueParseAndLogout(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	pair, err := svc.Issue(ctx, "user-1", "admin", "password", "ua", "127.0.0.1")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" {
		t.Fatal("令牌不应为空")
	}

	claims, err := svc.ParseAccess(ctx, pair.AccessToken)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if claims.UserID != "user-1" || claims.Role != "admin" {
		t.Fatalf("claims 不符: %+v", claims)
	}

	if _, err := svc.ParseAccess(ctx, pair.AccessToken+"x"); err == nil {
		t.Fatal("被篡改的令牌应失败")
	}

	if err := svc.Logout(ctx, claims.ID); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if _, err := svc.ParseAccess(ctx, pair.AccessToken); err == nil {
		t.Fatal("注销后令牌应失效")
	}
}

func TestRefreshRotation(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	pair, err := svc.Issue(ctx, "user-2", "user", "email_code", "ua", "ip")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	next, userID, err := svc.Refresh(ctx, pair.RefreshToken, "ua", "ip")
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if userID != "user-2" {
		t.Fatalf("userID 不符: %s", userID)
	}
	if next.RefreshToken == pair.RefreshToken {
		t.Fatal("刷新后应轮换刷新令牌")
	}
	if _, _, err := svc.Refresh(ctx, pair.RefreshToken, "ua", "ip"); err == nil {
		t.Fatal("旧刷新令牌应失效")
	}
}

// 刷新后旧访问令牌应立刻失效吗？—— 不应该。
// 分片上传的 PATCH 可能在刷新瞬间仍在途，若立刻删会话会误判为「登录过期」。
func TestRefreshKeepsOldAccessTokenUsable(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	pair, err := svc.Issue(ctx, "user-3", "admin", "password", "ua", "ip")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, _, err := svc.Refresh(ctx, pair.RefreshToken, "ua", "ip"); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if _, err := svc.ParseAccess(ctx, pair.AccessToken); err != nil {
		t.Fatalf("刷新后旧访问令牌应仍可用至自然过期，得到 %v", err)
	}
	// 但旧刷新令牌必须立即作废
	if _, _, err := svc.Refresh(ctx, pair.RefreshToken, "ua", "ip"); err == nil {
		t.Fatal("旧刷新令牌应失效")
	}
}
