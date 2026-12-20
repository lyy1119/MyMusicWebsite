// Command lyricstls 为 Rainmeter 桌面歌词插件提供本机 wss（TLS）入口。
//
// 网页经 HTTPS 打开时，部分浏览器会拦到本机的明文 ws:// 连接；这里在 127.0.0.1 上终止 TLS，
// 再把字节原样转发给插件的明文 WebSocket（默认 127.0.0.1:18765）。
//
// 自签名证书（SAN: IP 127.0.0.1 / ::1 / DNS localhost）首次运行时生成，
// 写入 %APPDATA%\Rainmeter\MyMusicLyrics\，并导出 MyMusicLyrics.cer 供系统信任。
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func defaultDir() string {
	base := os.Getenv("APPDATA")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "Rainmeter", "MyMusicLyrics")
}

func main() {
	var (
		listenAddr = flag.String("listen", "127.0.0.1:18766", "TLS 监听地址（wss）")
		upstream   = flag.String("upstream", "127.0.0.1:18765", "插件的明文 WebSocket 地址")
		dir        = flag.String("dir", defaultDir(), "证书与日志目录")
		trust      = flag.Bool("trust", false, "首次生成证书后加入当前用户的受信任根证书")
	)
	flag.Parse()

	logger, closeLog := openLogger(*dir)
	defer closeLog()

	cert, certFile, err := loadOrCreateCert(*dir)
	if err != nil {
		logger.Printf("准备证书失败: %v", err)
		os.Exit(1)
	}
	logger.Printf("证书: %s", certFile)
	if *trust {
		if err := trustCert(certFile, logger); err != nil {
			logger.Printf("信任证书失败（可手动双击 cert 文件安装到「受信任的根证书颁发机构」）: %v", err)
		}
	}

	srv := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	ln, err := tls.Listen("tcp", *listenAddr, srv)
	if err != nil {
		logger.Printf("监听 %s 失败: %v", *listenAddr, err)
		os.Exit(1)
	}
	logger.Printf("wss 已监听 %s，转发到 %s", *listenAddr, *upstream)

	for {
		conn, err := ln.Accept()
		if err != nil {
			logger.Printf("accept: %v", err)
			continue
		}
		go relay(conn, *upstream, logger)
	}
}

// relay 把一条 TLS 连接转发到明文 WebSocket 上游，任一方向结束就整体关闭。
func relay(conn net.Conn, upstream string, logger *log.Logger) {
	defer conn.Close()
	up, err := net.DialTimeout("tcp", upstream, 3*time.Second)
	if err != nil {
		logger.Printf("连接上游 %s 失败: %v", upstream, err)
		return
	}
	defer up.Close()

	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(up, conn)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(conn, up)
		done <- struct{}{}
	}()
	<-done
}

func openLogger(dir string) (*log.Logger, func()) {
	file, err := os.OpenFile(filepath.Join(dir, "tls-proxy.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return log.New(os.Stderr, "", log.LstdFlags), func() {}
	}
	return log.New(file, "", log.LstdFlags), func() { _ = file.Close() }
}

// loadOrCreateCert 读取已有证书，没有就生成一张自签名证书（有效期 10 年）。
func loadOrCreateCert(dir string) (tls.Certificate, string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return tls.Certificate{}, "", err
	}
	certPath := filepath.Join(dir, "tls-cert.pem")
	keyPath := filepath.Join(dir, "tls-key.pem")
	cerPath := filepath.Join(dir, "MyMusicLyrics.cer")

	if cert, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil {
		return cert, cerPath, nil
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, "", err
	}
	tmpl := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "MyMusicWebsite Desktop Lyrics"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		return tls.Certificate{}, "", err
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return tls.Certificate{}, "", err
	}
	// 供 Windows 证书管理器导入（双击即可安装）
	if err := os.WriteFile(cerPath, certPEM, 0o644); err != nil {
		return tls.Certificate{}, "", err
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	return cert, cerPath, nil
}

// trustCert 把证书加入当前用户的受信任根证书（无需管理员），失败也不影响运行。
func trustCert(certPath string, logger *log.Logger) error {
	certutil, err := exec.LookPath("certutil")
	if err != nil {
		return errors.New("找不到 certutil")
	}
	out, err := exec.Command(certutil, "-user", "-addstore", "Root", certPath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, string(out))
	}
	logger.Printf("证书已加入当前用户受信任根证书")
	return nil
}
