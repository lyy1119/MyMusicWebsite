// Package mail 发送事务性邮件。企业邮箱普遍要求 SSL 直连 465，
// 因此走隐式 TLS（不是 STARTTLS）。
package mail

import (
	"crypto/tls"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"time"
)

type Sender struct {
	host    string
	port    int
	user    string
	pass    string
	from    string
	enabled bool
}

func New(host string, port int, user, pass, from string) *Sender {
	if from == "" {
		from = user
	}
	return &Sender{
		host: host, port: port, user: user, pass: pass, from: from,
		enabled: host != "" && user != "" && pass != "",
	}
}

func (s *Sender) Enabled() bool { return s.enabled }

// Send 用隐式 TLS 直连投递纯文本邮件。
func (s *Sender) Send(to, subject, body string) error {
	if !s.enabled {
		return fmt.Errorf("mail: SMTP 未配置")
	}
	addr := net.JoinHostPort(s.host, fmt.Sprint(s.port))
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
		ServerName: s.host,
		MinVersion: tls.VersionTLS12,
	})
	if err != nil {
		return fmt.Errorf("mail: dial: %w", err)
	}
	defer conn.Close()

	client, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return fmt.Errorf("mail: client: %w", err)
	}
	defer client.Close()

	if ok, _ := client.Extension("AUTH"); ok {
		if err := client.Auth(smtp.PlainAuth("", s.user, s.pass, s.host)); err != nil {
			return fmt.Errorf("mail: auth: %w", err)
		}
	}
	if err := client.Mail(s.from); err != nil {
		return fmt.Errorf("mail: mail from: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("mail: rcpt: %w", err)
	}
	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("mail: data: %w", err)
	}
	if _, err := wc.Write(buildMessage(s.from, to, subject, body)); err != nil {
		wc.Close()
		return fmt.Errorf("mail: write: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("mail: close: %w", err)
	}
	return client.Quit()
}

func buildMessage(from, to, subject, body string) []byte {
	header := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n"+
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n"+
		"Content-Transfer-Encoding: 8bit\r\n\r\n",
		from, to, mime.QEncoding.Encode("utf-8", subject),
		time.Now().Format(time.RFC1123Z))
	return []byte(header + body)
}
