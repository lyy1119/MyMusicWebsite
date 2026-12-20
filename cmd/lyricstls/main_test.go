package main

import (
	"crypto/tls"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func openTestLogger() *log.Logger { return log.New(os.Stderr, "", log.LstdFlags) }

// TestCertGenerationAndRelay 验证：首次运行生成证书；TLS 连接能转发到明文上游。
func TestCertGenerationAndRelay(t *testing.T) {
	dir := t.TempDir()
	cert, cerPath, err := loadOrCreateCert(dir)
	if err != nil {
		t.Fatalf("loadOrCreateCert: %v", err)
	}
	if len(cert.Certificate) == 0 {
		t.Fatal("没有生成证书")
	}
	if _, _, err := loadOrCreateCert(dir); err != nil {
		t.Fatalf("再次读取证书失败: %v", err)
	}
	if filepath.Base(cerPath) != "MyMusicLyrics.cer" {
		t.Fatalf("导出证书文件名不符: %s", cerPath)
	}

	// 明文上游：回显
	up, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("upstream listen: %v", err)
	}
	defer up.Close()
	go func() {
		c, err := up.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.Copy(c, c)
	}()

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatalf("tls listen: %v", err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go relay(c, up.Addr().String(), openTestLogger())
	}()

	conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("tls dial: %v", err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("hello")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(buf) != "hello" {
		t.Fatalf("回显不符: %q", string(buf))
	}
}
