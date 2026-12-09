// Package auth 负责登录凭证：邮箱验证码、密码哈希、访问令牌与刷新令牌。
// 所有临时态（验证码、会话）写在 cache（生产为 Redis），不落 SQLite。
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/argon2"

	"github.com/lyy1119/MyMusicWebsite/internal/cache"
)

var (
	ErrInvalidCode     = errors.New("auth: invalid code")
	ErrCodeExpired     = errors.New("auth: code expired")
	ErrTooManyAttempts = errors.New("auth: too many attempts")
	ErrRateLimited     = errors.New("auth: rate limited")
	ErrInvalidToken    = errors.New("auth: invalid token")
	ErrBadPassword     = errors.New("auth: bad password")
)

const (
	AccessTTL      = 15 * time.Minute
	RefreshTTL     = 30 * 24 * time.Hour
	CodeTTL        = 10 * time.Minute
	CodeMaxRetry   = 5
	CodeResendWait = 60 * time.Second
)

type Service struct {
	kv         cache.KV
	jwtSecret  []byte
	issuer     string
	codesToLog bool
}

func New(kv cache.KV, jwtSecret []byte, logCodes bool) *Service {
	if len(jwtSecret) == 0 {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		jwtSecret = b
	}
	return &Service{kv: kv, jwtSecret: jwtSecret, issuer: "mymusicwebsite", codesToLog: logCodes}
}

// ---------------------------------------------------------------- 密码

// HashPassword 用 Argon2id 生成可自解释的编码串：$argon2id$v=19$m=...,t=...,p=...$salt$hash
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	const (
		timeCost   = 3
		memory     = 64 * 1024
		threads    = 2
		keyLength  = 32
		saltLength = 16
	)
	key := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, keyLength)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		memory, timeCost, threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword 校验密码；解析失败或算法不匹配一律视为不通过。
func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var memory uint32
	var timeCost uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &timeCost, &threads); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// ---------------------------------------------------------------- 验证码

const codeAlphabet = "0123456789"

// SendCode 生成 6 位验证码并写入缓存；返回明文仅用于本地无 SMTP 时打印。
// 同一邮箱 60 秒内只允许一次（Redis 自增 + TTL）。
func (s *Service) SendCode(ctx context.Context, email, purpose string) (string, error) {
	rlKey := "auth:code:ratelimit:" + email
	n, err := s.kv.Incr(ctx, rlKey, CodeResendWait)
	if err != nil {
		return "", err
	}
	if n > 1 {
		return "", ErrRateLimited
	}

	code := randomDigits(6)
	payload := map[string]any{
		"hash":     codeHash(code, email, purpose),
		"attempts": 0,
		"max":      CodeMaxRetry,
	}
	raw, _ := json.Marshal(payload)
	if err := s.kv.Set(ctx, codeKey(email, purpose), string(raw), CodeTTL); err != nil {
		return "", err
	}
	return code, nil
}

// VerifyCode 校验并消费验证码（成功后立即删除，防重放）。
func (s *Service) VerifyCode(ctx context.Context, email, purpose, code string) error {
	key := codeKey(email, purpose)
	raw, err := s.kv.Get(ctx, key)
	if errors.Is(err, cache.ErrNotFound) {
		return ErrCodeExpired
	}
	if err != nil {
		return err
	}

	var payload struct {
		Hash     string `json:"hash"`
		Attempts int    `json:"attempts"`
		Max      int    `json:"max"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return ErrCodeExpired
	}
	if payload.Attempts >= payload.Max {
		_ = s.kv.Del(ctx, key)
		return ErrTooManyAttempts
	}
	if subtle.ConstantTimeCompare([]byte(payload.Hash), []byte(codeHash(code, email, purpose))) != 1 {
		payload.Attempts++
		next, _ := json.Marshal(payload)
		_ = s.kv.Set(ctx, key, string(next), CodeTTL)
		return ErrInvalidCode
	}
	_ = s.kv.Del(ctx, key)
	_ = s.kv.Del(ctx, "auth:login_fail:"+email)
	return nil
}

func (s *Service) CodesLoggedToStdout() bool { return s.codesToLog }

// ---------------------------------------------------------------- 会话

type Claims struct {
	UserID string `json:"sub"`
	Role   string `json:"role"`
	Method string `json:"method"`
	jwt.RegisteredClaims
}

type TokenPair struct {
	AccessToken      string `json:"access_token"`
	TokenType        string `json:"token_type"`
	ExpiresIn        int64  `json:"expires_in"`
	RefreshToken     string `json:"refresh_token"`
	RefreshExpiresIn int64  `json:"refresh_expires_in"`
}

type sessionRecord struct {
	UserID       string `json:"user_id"`
	Role         string `json:"role"`
	Method       string `json:"method"`
	RefreshHash  string `json:"refresh_hash"`
	UserAgent    string `json:"ua"`
	IP           string `json:"ip"`
	CreatedAt    int64  `json:"created_at"`
}

// Issue 为指定用户签发一对令牌，并把会话写入缓存。
func (s *Service) Issue(ctx context.Context, userID, role, method, ua, ip string) (TokenPair, error) {
	jti := randomHex(16)
	refresh := randomHex(32)
	refreshHash := sha256Hex(refresh)
	now := time.Now()

	rec := sessionRecord{
		UserID: userID, Role: role, Method: method,
		RefreshHash: refreshHash, UserAgent: ua, IP: ip, CreatedAt: now.Unix(),
	}
	raw, _ := json.Marshal(rec)
	if err := s.kv.Set(ctx, "auth:session:"+jti, string(raw), RefreshTTL); err != nil {
		return TokenPair{}, err
	}
	if err := s.kv.Set(ctx, "auth:refresh:"+refreshHash, jti, RefreshTTL); err != nil {
		return TokenPair{}, err
	}

	claims := Claims{
		UserID: userID, Role: role, Method: method,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti,
			Issuer:    s.issuer,
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(AccessTTL)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(s.jwtSecret)
	if err != nil {
		return TokenPair{}, err
	}
	return TokenPair{
		AccessToken:      signed,
		TokenType:        "Bearer",
		ExpiresIn:        int64(AccessTTL.Seconds()),
		RefreshToken:     refresh,
		RefreshExpiresIn: int64(RefreshTTL.Seconds()),
	}, nil
}

// ParseAccess 校验 JWT 并确认会话仍然存在（支持主动吊销）。
func (s *Service) ParseAccess(ctx context.Context, token string) (*Claims, error) {
	claims := &Claims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, ErrInvalidToken
		}
		return s.jwtSecret, nil
	})
	if err != nil || !parsed.Valid {
		return nil, fmt.Errorf("%w: JWT 校验失败 (%v)", ErrInvalidToken, err)
	}
	if _, err := s.kv.Get(ctx, "auth:session:"+claims.ID); err != nil {
		return nil, fmt.Errorf("%w: 会话不存在或已过期 (jti=%s)", ErrInvalidToken, claims.ID)
	}
	return claims, nil
}

// Refresh 轮换令牌：旧刷新令牌即刻失效，返回新令牌与用户 ID。
func (s *Service) Refresh(ctx context.Context, refreshToken, ua, ip string) (TokenPair, string, error) {
	hash := sha256Hex(refreshToken)
	jti, err := s.kv.Get(ctx, "auth:refresh:"+hash)
	if errors.Is(err, cache.ErrNotFound) {
		return TokenPair{}, "", ErrInvalidToken
	}
	if err != nil {
		return TokenPair{}, "", err
	}
	raw, err := s.kv.Get(ctx, "auth:session:"+jti)
	if err != nil {
		return TokenPair{}, "", ErrInvalidToken
	}
	var rec sessionRecord
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		return TokenPair{}, "", ErrInvalidToken
	}
	if !hmac.Equal([]byte(rec.RefreshHash), []byte(hash)) {
		return TokenPair{}, "", ErrInvalidToken
	}
	// 刷新令牌立刻作废（防重放），但旧会话保留到访问令牌自然过期为止。
	// 否则刷新瞬间的在途请求（尤其是分片上传的 PATCH）会带着旧令牌被 401。
	_ = s.kv.Del(ctx, "auth:refresh:"+hash)
	_ = s.kv.Set(ctx, "auth:session:"+jti, raw, AccessTTL)
	pair, err := s.Issue(ctx, rec.UserID, rec.Role, rec.Method, ua, ip)
	return pair, rec.UserID, err
}

// Logout 吊销会话与刷新令牌。
func (s *Service) Logout(ctx context.Context, jti string) error {
	raw, err := s.kv.Get(ctx, "auth:session:"+jti)
	if err == nil {
		var rec sessionRecord
		if json.Unmarshal([]byte(raw), &rec) == nil && rec.RefreshHash != "" {
			_ = s.kv.Del(ctx, "auth:refresh:"+rec.RefreshHash)
		}
	}
	// 写黑名单，避免在访问令牌剩余有效期内继续可用。
	_ = s.kv.Set(ctx, "auth:revoked:"+jti, "1", AccessTTL)
	return s.kv.Del(ctx, "auth:session:"+jti)
}

// CountLoginFailure 记录失败次数，超过阈值视为锁定。
func (s *Service) CountLoginFailure(ctx context.Context, identity string) (int64, error) {
	return s.kv.Incr(ctx, "auth:login_fail:"+identity, 15*time.Minute)
}

func (s *Service) LoginFailures(ctx context.Context, identity string) int64 {
	raw, err := s.kv.Get(ctx, "auth:login_fail:"+identity)
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(raw, 10, 64)
	return n
}

func (s *Service) ResetLoginFailure(ctx context.Context, identity string) {
	_ = s.kv.Del(ctx, "auth:login_fail:"+identity)
}

// ---------------------------------------------------------------- 工具

func codeKey(email, purpose string) string {
	return "auth:code:" + purpose + ":" + strings.ToLower(strings.TrimSpace(email))
}

func codeHash(code, email, purpose string) string {
	return sha256Hex(strings.ToUpper(code) + "|" + strings.ToLower(strings.TrimSpace(email)) + "|" + purpose)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func randomDigits(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, n)
	for i := range out {
		out[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(out)
}
