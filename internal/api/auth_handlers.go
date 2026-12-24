package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"regexp"
	"slices"
	"strings"

	"github.com/lyy1119/MyMusicWebsite/internal/auth"
	"github.com/lyy1119/MyMusicWebsite/internal/media"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

var handleRe = regexp.MustCompile(`^[A-Za-z0-9_-]{2,32}$`)

// hexColorRe 限制主题色必须是 #rrggbb，避免把任意字符串塞进 CSS 变量
var hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

var codePurposes = map[string]string{
	"login":           "登录",
	"password_change": "修改密码",
	"email_change":    "变更邮箱",
	"account_init":    "账号激活",
}

type loginResponse struct {
	AccessToken      string     `json:"access_token"`
	TokenType        string     `json:"token_type"`
	ExpiresIn        int64      `json:"expires_in"`
	RefreshToken     string     `json:"refresh_token"`
	RefreshExpiresIn int64      `json:"refresh_expires_in"`
	User             store.User `json:"user"`
}

func newLoginResponse(pair auth.TokenPair, u store.User) loginResponse {
	return loginResponse{
		AccessToken: pair.AccessToken, TokenType: pair.TokenType, ExpiresIn: pair.ExpiresIn,
		RefreshToken: pair.RefreshToken, RefreshExpiresIn: pair.RefreshExpiresIn, User: u,
	}
}

// handleRequestCode 发送邮箱验证码。不存在账号时同样返回 202，避免账号枚举。
func (s *Server) handleRequestCode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email   string `json:"email"`
		Purpose string `json:"purpose"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	body.Email = strings.ToLower(strings.TrimSpace(body.Email))
	if !validEmail(body.Email) {
		writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "邮箱格式不正确",
			[]fieldErr{{Field: "email", Code: "invalid", Message: "邮箱格式不正确"}})
		return
	}
	if body.Purpose == "" {
		body.Purpose = "login"
	}
	label, ok := codePurposes[body.Purpose]
	if !ok {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "不支持的验证码用途")
		return
	}

	user, _, err := s.store.GetUserForLogin(r.Context(), body.Email)
	if errors.Is(err, store.ErrNotFound) {
		// 对外仍返回 202（避免账号枚举），但要留痕：
		// 否则运维在日志里看不到任何东西，会误以为「验证码没打印」
		s.log.Info("验证码请求：该邮箱没有对应账号（按防枚举策略仍返回 202，不生成验证码）",
			"email", body.Email, "purpose", body.Purpose)
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "服务异常", err.Error())
		return
	}
	if user.Status == "suspended" {
		writeProblem(w, http.StatusForbidden, "账号已停用", "请联系管理员")
		return
	}

	code, err := s.auth.SendCode(r.Context(), body.Email, body.Purpose)
	if errors.Is(err, auth.ErrRateLimited) {
		writeProblem(w, http.StatusTooManyRequests, "请求过于频繁", "同一邮箱 10 秒内只能请求一次验证码")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "验证码生成失败", err.Error())
		return
	}

	if s.mail.Enabled() {
		text := fmt.Sprintf("你好 %s：\n\n本次「%s」的验证码是 %s，10 分钟内有效。\n如果这不是你本人操作，请忽略本邮件。\n\n—— MyMusicWebsite",
			user.Handle, label, code)
		if err := s.mail.Send(body.Email, "MyMusicWebsite 验证码："+code, text); err != nil {
			s.log.Error("发送验证码邮件失败", "email", body.Email, "err", err)
			writeProblem(w, http.StatusBadGateway, "邮件发送失败", "请稍后重试或联系管理员")
			return
		}
	} else {
		s.log.Warn("SMTP 未配置，验证码仅打印到日志", "email", body.Email, "purpose", body.Purpose, "code", code)
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Type       string `json:"type"`
		Identity   string `json:"identity"`
		Credential string `json:"credential"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	body.Identity = strings.TrimSpace(body.Identity)
	if body.Identity == "" || body.Credential == "" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "identity 与 credential 不能为空")
		return
	}

	if s.auth.LoginFailures(r.Context(), body.Identity) >= 5 {
		writeProblem(w, http.StatusTooManyRequests, "尝试次数过多", "账号已临时锁定，请 15 分钟后再试")
		return
	}

	user, passwordHash, err := s.store.GetUserForLogin(r.Context(), body.Identity)
	if errors.Is(err, store.ErrNotFound) {
		s.recordFailure(r, body.Identity)
		writeProblem(w, http.StatusUnauthorized, "登录失败", "账号或凭证不正确")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "服务异常", err.Error())
		return
	}
	if user.Status == "suspended" {
		writeProblem(w, http.StatusForbidden, "账号已停用", "请联系管理员")
		return
	}

	switch body.Type {
	case "email_code":
		if err := s.auth.VerifyCode(r.Context(), user.Email, "login", body.Credential); err != nil {
			s.recordFailure(r, body.Identity)
			switch {
			case errors.Is(err, auth.ErrTooManyAttempts):
				writeProblem(w, http.StatusTooManyRequests, "验证码错误次数过多", "请重新获取验证码")
			case errors.Is(err, auth.ErrRateLimited):
				writeProblem(w, http.StatusTooManyRequests, "请求过于频繁", "请稍后再试")
			default:
				writeProblem(w, http.StatusUnauthorized, "登录失败", "验证码不正确或已过期")
			}
			return
		}
	case "password":
		if passwordHash == "" || !auth.VerifyPassword(passwordHash, body.Credential) {
			s.recordFailure(r, body.Identity)
			writeProblem(w, http.StatusUnauthorized, "登录失败", "账号或凭证不正确")
			return
		}
	default:
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "type 只能是 email_code 或 password")
		return
	}

	s.auth.ResetLoginFailure(r.Context(), body.Identity)
	pair, err := s.auth.Issue(r.Context(), user.ID, user.Role, body.Type, r.UserAgent(), clientIP(r))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "会话创建失败", err.Error())
		return
	}
	s.store.TouchLogin(r.Context(), user.ID)
	if fresh, err := s.store.GetUser(r.Context(), user.ID); err == nil {
		user = fresh
	}
	s.store.InsertAudit(r.Context(), user.ID, "auth.login", "user", user.ID,
		map[string]any{"method": body.Type}, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, newLoginResponse(pair, user))
}

func (s *Server) recordFailure(r *http.Request, identity string) {
	if _, err := s.auth.CountLoginFailure(r.Context(), identity); err != nil {
		s.log.Warn("记录登录失败次数出错", "err", err)
	}
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := decodeJSON(r, &body); err != nil || body.RefreshToken == "" {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", "refresh_token 不能为空")
		return
	}
	pair, userID, err := s.auth.Refresh(r.Context(), body.RefreshToken, r.UserAgent(), clientIP(r))
	if err != nil {
		writeProblem(w, http.StatusUnauthorized, "刷新失败", "刷新令牌无效或已过期")
		return
	}
	user, err := s.store.GetUser(r.Context(), userID)
	if err != nil {
		writeProblem(w, http.StatusUnauthorized, "账号不存在", "该账号已被删除")
		return
	}
	writeJSON(w, http.StatusOK, newLoginResponse(pair, user))
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if claims := claimsFrom(r); claims != nil {
		if err := s.auth.Logout(r.Context(), claims.ID); err != nil {
			s.log.Warn("注销会话失败", "err", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- 当前用户

type meResponse struct {
	store.User
	Preferences mePreferences `json:"preferences"`
	Quota       meQuota       `json:"quota"`
}

type mePreferences struct {
	ColorScheme string `json:"color_scheme"`
	Locale      string `json:"locale"`
	// NavStyle 页面导航样式：dock（底部泊靠）｜classic（顶栏）
	NavStyle string `json:"nav_style"`
	// PlayerStyle 播放小组件样式：dock（悬浮胶囊）｜classic（贴底整条）
	PlayerStyle string `json:"player_style"`
	// Accent 控件主题色（#rrggbb），空串表示使用内置默认色
	Accent string `json:"accent"`
	// 播放页封面毛玻璃背景
	CoverBackground      bool `json:"cover_background"`
	CoverBackgroundSongs bool `json:"cover_background_songs"`
	CoverBackgroundMV    bool `json:"cover_background_mv"`
	CoverBackgroundBlur  int  `json:"cover_background_blur"`
	// 默认音质 / 默认画质（没有这个设置时就是 hq / high）
	DefaultAudioQuality string `json:"default_audio_quality"`
	DefaultVideoQuality string `json:"default_video_quality"`
}

type meQuota struct {
	LimitBytes int64 `json:"limit_bytes"`
	UsedBytes  int64 `json:"used_bytes"`
}

func newMeResponse(u store.User, prefs store.Preferences) meResponse {
	// 历史 Ogg 偏好归入无损。旧数据中的原声或未知值不应触发自动选源。
	if prefs.DefaultAudioQuality == "lossless_ogg" {
		prefs.DefaultAudioQuality = "lossless"
	}
	if media.TierIndex(prefs.DefaultAudioQuality) < 0 {
		prefs.DefaultAudioQuality = store.DefaultAudioQualityDefault
	}
	return meResponse{
		User: u,
		Preferences: mePreferences{
			ColorScheme:          prefs.ColorScheme,
			Locale:               prefs.Locale,
			NavStyle:             prefs.NavStyle,
			PlayerStyle:          prefs.PlayerStyle,
			Accent:               prefs.Accent,
			CoverBackground:      prefs.CoverBackground,
			CoverBackgroundSongs: prefs.CoverBackgroundSongs,
			CoverBackgroundMV:    prefs.CoverBackgroundMV,
			CoverBackgroundBlur:  prefs.CoverBackgroundBlur,
			DefaultAudioQuality:  prefs.DefaultAudioQuality,
			DefaultVideoQuality:  prefs.DefaultVideoQuality,
		},
		Quota: meQuota{LimitBytes: u.UploadLimitBytes, UsedBytes: u.UploadUsedBytes},
	}
}

func (s *Server) handleGetMe(w http.ResponseWriter, r *http.Request) {
	me := userFrom(r)
	prefs, err := s.store.GetPreferences(r.Context(), me.ID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, newMeResponse(*me, prefs))
}

func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	me := userFrom(r)
	var body struct {
		Handle      *string `json:"handle"`
		DisplayName *string `json:"display_name"`
		// Email 用户自助修改邮箱
		Email       *string `json:"email"`
		ColorScheme *string `json:"color_scheme"`
		Locale      *string `json:"locale"`
		NavStyle    *string `json:"nav_style"`
		PlayerStyle *string `json:"player_style"`
		Accent      *string `json:"accent"`

		CoverBackground      *bool   `json:"cover_background"`
		CoverBackgroundSongs *bool   `json:"cover_background_songs"`
		CoverBackgroundMV    *bool   `json:"cover_background_mv"`
		CoverBackgroundBlur  *int    `json:"cover_background_blur"`
		DefaultAudioQuality  *string `json:"default_audio_quality"`
		DefaultVideoQuality  *string `json:"default_video_quality"`
		// Volume 已改为只存本地（localStorage）；这里保留字段用于兼容旧客户端，直接忽略
		Volume *int `json:"volume"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	patch := store.UserPatch{}
	if body.Email != nil {
		email := strings.ToLower(strings.TrimSpace(*body.Email))
		if !validEmail(email) {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "邮箱格式不正确",
				[]fieldErr{{Field: "email", Code: "invalid", Message: "格式不合法"}})
			return
		}
		if email != strings.ToLower(me.Email) {
			patch.Email = &email
		}
	}
	if body.Handle != nil {
		if me.Role == "audience" {
			writeProblem(w, http.StatusForbidden, "无权限", "听众角色不允许修改用户 ID")
			return
		}
		h := strings.TrimSpace(*body.Handle)
		if !handleRe.MatchString(h) {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "用户 ID 只允许 2-32 位字母、数字、下划线或短横线",
				[]fieldErr{{Field: "handle", Code: "invalid", Message: "格式不合法"}})
			return
		}
		patch.Handle = &h
	}
	if body.DisplayName != nil {
		patch.DisplayName = body.DisplayName
	}
	// 偏好先校验，避免用户名改成功、样式却非法
	prefsPatch := store.PreferencesPatch{}
	if body.ColorScheme != nil {
		if !validColorScheme(*body.ColorScheme) {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "color_scheme 只能是 light、dark 或 auto",
				[]fieldErr{{Field: "color_scheme", Code: "invalid", Message: "取值不合法"}})
			return
		}
		prefsPatch.ColorScheme = body.ColorScheme
	}
	if body.Locale != nil {
		locale := strings.TrimSpace(*body.Locale)
		if locale == "" || len(locale) > 20 {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "locale 需为 1-20 个字符",
				[]fieldErr{{Field: "locale", Code: "invalid", Message: "长度不合法"}})
			return
		}
		prefsPatch.Locale = &locale
	}
	if body.NavStyle != nil {
		style := strings.TrimSpace(*body.NavStyle)
		if !validUIStyle(style) {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "nav_style 只能是 dock 或 classic",
				[]fieldErr{{Field: "nav_style", Code: "invalid", Message: "取值不合法"}})
			return
		}
		prefsPatch.NavStyle = &style
	}
	if body.PlayerStyle != nil {
		style := strings.TrimSpace(*body.PlayerStyle)
		if !validUIStyle(style) {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "player_style 只能是 dock 或 classic",
				[]fieldErr{{Field: "player_style", Code: "invalid", Message: "取值不合法"}})
			return
		}
		prefsPatch.PlayerStyle = &style
	}
	if body.Accent != nil {
		accent := strings.TrimSpace(*body.Accent)
		// 空串表示恢复内置默认色
		if accent != "" && !hexColorRe.MatchString(accent) {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "accent 需为 #rrggbb 形式",
				[]fieldErr{{Field: "accent", Code: "invalid", Message: "颜色格式不合法"}})
			return
		}
		prefsPatch.Accent = &accent
	}
	// 封面毛玻璃背景：开关、歌曲/MV 是否生效、模糊强度
	if body.CoverBackground != nil {
		prefsPatch.CoverBackground = body.CoverBackground
	}
	if body.CoverBackgroundSongs != nil {
		prefsPatch.CoverBackgroundSongs = body.CoverBackgroundSongs
	}
	if body.CoverBackgroundMV != nil {
		prefsPatch.CoverBackgroundMV = body.CoverBackgroundMV
	}
	if body.CoverBackgroundBlur != nil {
		blur := *body.CoverBackgroundBlur
		if blur < store.CoverBlurMin || blur > store.CoverBlurMax {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败",
				fmt.Sprintf("cover_background_blur 需在 %d-%d 之间", store.CoverBlurMin, store.CoverBlurMax),
				[]fieldErr{{Field: "cover_background_blur", Code: "invalid", Message: "超出取值范围"}})
			return
		}
		prefsPatch.CoverBackgroundBlur = &blur
	}
	if body.DefaultAudioQuality != nil {
		value := strings.TrimSpace(*body.DefaultAudioQuality)
		if media.TierIndex(value) < 0 {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败",
				"默认音质只能是 "+strings.Join(media.AudioTierOrder, "/"),
				[]fieldErr{{Field: "default_audio_quality", Code: "invalid", Message: "取值不合法"}})
			return
		}
		prefsPatch.DefaultAudioQuality = &value
	}
	if body.DefaultVideoQuality != nil {
		value := strings.TrimSpace(*body.DefaultVideoQuality)
		if !slices.Contains(store.DefaultVideoQualities, value) {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败",
				"默认画质只能是 "+strings.Join(store.DefaultVideoQualities, "/"),
				[]fieldErr{{Field: "default_video_quality", Code: "invalid", Message: "取值不合法"}})
			return
		}
		prefsPatch.DefaultVideoQuality = &value
	}

	updated, err := s.store.UpdateUser(r.Context(), me.ID, patch)
	if errors.Is(err, store.ErrConflict) {
		writeProblem(w, http.StatusConflict, "已被占用", "用户 ID 或邮箱已被其他人使用")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "更新失败", err.Error())
		return
	}
	prefs, err := s.store.UpdatePreferences(r.Context(), me.ID, prefsPatch)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "保存偏好失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), me.ID, "profile.update", "user", me.ID, nil, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, newMeResponse(updated, prefs))
}

// ---------------------------------------------------------------- 工具

func validColorScheme(v string) bool {
	return v == "light" || v == "dark" || v == "auto"
}

func validUIStyle(v string) bool {
	return v == store.StyleDock || v == store.StyleClassic
}

func validEmail(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s && strings.Contains(s, "@")
}

func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		if i := strings.IndexByte(v, ','); i > 0 {
			return strings.TrimSpace(v[:i])
		}
		return strings.TrimSpace(v)
	}
	return r.RemoteAddr
}

// handleSetPassword 设置 / 修改 / 删除登录密码。
// 安全要求（Readme 1.2）：必须先用邮箱验证码二次校验；new_password 传空串表示删除密码。
func (s *Server) handleSetPassword(w http.ResponseWriter, r *http.Request) {
	me := userFrom(r)
	// 管理员可以针对单个账号锁定密码修改
	if me.PasswordChangeLocked {
		// 文案只说"被禁止"，不再提示改用邮箱验证码 ——
		// 被禁的账号可能本来就有密码，不该暗示"只能走验证码"
		writeProblem(w, http.StatusForbidden, "该用户被禁止修改密码", "")
		return
	}
	var body struct {
		Code        string `json:"code"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}

	code := strings.TrimSpace(body.Code)
	if code == "" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "需要邮箱验证码")
		return
	}
	if err := s.auth.VerifyCode(r.Context(), me.Email, "password_change", code); err != nil {
		switch {
		case errors.Is(err, auth.ErrTooManyAttempts):
			writeProblem(w, http.StatusTooManyRequests, "验证码错误次数过多", "请重新获取验证码")
		case errors.Is(err, auth.ErrRateLimited):
			writeProblem(w, http.StatusTooManyRequests, "请求过于频繁", "请稍后再试")
		default:
			writeProblem(w, http.StatusUnauthorized, "验证失败", "验证码不正确或已过期")
		}
		return
	}

	password := strings.TrimSpace(body.NewPassword)
	if password == "" {
		// 删除密码：之后只能通过邮箱验证码登录
		empty := ""
		if _, err := s.store.UpdateUser(r.Context(), me.ID, store.UserPatch{PasswordHash: &empty}); err != nil {
			writeProblem(w, http.StatusInternalServerError, "删除失败", err.Error())
			return
		}
		s.store.InsertAudit(r.Context(), me.ID, "me.password_clear", "user", me.ID, nil,
			clientIP(r), r.UserAgent())
		writeJSON(w, http.StatusOK, map[string]any{"has_password": false})
		return
	}
	if len(password) < 8 || len(password) > 128 {
		writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "密码长度需为 8-128 个字符",
			[]fieldErr{{Field: "new_password", Code: "invalid", Message: "长度需为 8-128 个字符"}})
		return
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "保存失败", err.Error())
		return
	}
	if _, err := s.store.UpdateUser(r.Context(), me.ID, store.UserPatch{PasswordHash: &hash}); err != nil {
		writeProblem(w, http.StatusInternalServerError, "保存失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), me.ID, "me.password_set", "user", me.ID, nil,
		clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, map[string]any{"has_password": true})
}
