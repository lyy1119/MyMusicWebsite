package mail

import (
	"strings"
	"testing"
)

func TestEnabledRequiresAllCredentials(t *testing.T) {
	if New("", 465, "", "", "").Enabled() {
		t.Fatal("全空不应启用")
	}
	if New("smtp.example.com", 465, "user", "", "").Enabled() {
		t.Fatal("缺少密码不应启用")
	}
	if New("smtp.example.com", 465, "", "pass", "").Enabled() {
		t.Fatal("缺少用户不应启用")
	}
	if !New("smtp.example.com", 465, "user", "pass", "").Enabled() {
		t.Fatal("三项齐全应启用")
	}
}

func TestFromFallsBackToUser(t *testing.T) {
	s := New("smtp.example.com", 465, "bot@example.com", "pass", "")
	if s.from != "bot@example.com" {
		t.Fatalf("from 应回退到 user，实际 %q", s.from)
	}
	s = New("smtp.example.com", 465, "bot@example.com", "pass", "noreply@example.com")
	if s.from != "noreply@example.com" {
		t.Fatalf("显式 from 未生效: %q", s.from)
	}
}

func TestSendWithoutConfigReturnsError(t *testing.T) {
	err := New("", 0, "", "", "").Send("to@example.com", "主题", "正文")
	if err == nil {
		t.Fatal("未配置时发送应返回错误")
	}
	if !strings.Contains(err.Error(), "SMTP") {
		t.Fatalf("错误信息应说明 SMTP 未配置: %v", err)
	}
}
