package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// 注册申请：访客填邮箱 + 想要的用户 ID 提交，管理员在后台审核。
//
// 审核通过时直接创建 active 用户（role=user），不设密码：
// 新用户用「邮箱验证码」登录后，可在 设置 → 账号 里自行设置密码。
// 这样即使站点没配 SMTP（验证码打印到日志）也能走通注册流程。

// handleRegister 是公开接口：提交注册申请。
func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Handle string `json:"handle"`
		Email  string `json:"email"`
		Note   string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	// 后台「站点设置 → 开放注册」关掉时，不再接受新的注册申请
	if settings, err := s.store.GetSettings(r.Context()); err == nil {
		if open, _ := settings["registration_open"].(bool); !open {
			writeProblem(w, http.StatusForbidden, "当前未开放注册", "站点暂时关闭了自助注册，请联系管理员")
			return
		}
	}

	handle := strings.TrimSpace(body.Handle)
	email := strings.ToLower(strings.TrimSpace(body.Email))
	note := strings.TrimSpace(body.Note)
	if len(note) > 200 {
		note = note[:200]
	}

	fields := []fieldErr{}
	if !handleRe.MatchString(handle) {
		fields = append(fields, fieldErr{Field: "handle", Code: "invalid", Message: "2-32 位字母、数字、下划线或短横线"})
	}
	if !validEmail(email) {
		fields = append(fields, fieldErr{Field: "email", Code: "invalid", Message: "邮箱格式不正确"})
	}
	if len(fields) > 0 {
		writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "请检查字段", fields)
		return
	}

	// 限流：同一来源 IP 每小时最多 5 次，避免刷注册
	if !s.allowRegisterAttempt(clientIP(r)) {
		writeProblem(w, http.StatusTooManyRequests, "提交过于频繁", "请稍后再试")
		return
	}

	// 已被注册的 ID / 邮箱直接拒绝（这种情况可以明确告知，不涉及枚举他人账号）
	if _, _, err := s.store.GetUserForLogin(r.Context(), email); err == nil {
		writeProblem(w, http.StatusConflict, "邮箱已被使用", "这个邮箱已经注册过了，可以直接登录")
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusInternalServerError, "服务异常", err.Error())
		return
	}
	if _, _, err := s.store.GetUserForLogin(r.Context(), handle); err == nil {
		writeProblem(w, http.StatusConflict, "ID 已被占用", "换一个用户 ID 试试")
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusInternalServerError, "服务异常", err.Error())
		return
	}

	req, err := s.store.CreateRegistration(r.Context(), store.NewRegistration{
		ID: uuid.NewString(), Handle: handle, Email: email,
		Note: note, IP: clientIP(r), UserAgent: r.UserAgent(),
	})
	if errors.Is(err, store.ErrConflict) {
		writeProblem(w, http.StatusConflict, "已提交过申请", "这个邮箱或 ID 已有一条待审核的申请，请等待管理员处理")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "提交失败", err.Error())
		return
	}

	s.store.InsertAudit(r.Context(), "", "registration.submit", "registration_request", req.ID,
		map[string]any{"handle": req.Handle, "email": req.Email}, clientIP(r), r.UserAgent())
	s.notifyAdminsRegistration(r, req)

	writeJSON(w, http.StatusAccepted, map[string]any{
		"id":      req.ID,
		"status":  req.Status,
		"message": "已提交，等待管理员审核",
	})
}

// notifyAdminsRegistration 把新申请推给所有管理员：
// 站内表现为后台角标与审核列表；若配置了 SMTP，再顺带发一封提醒邮件。
func (s *Server) notifyAdminsRegistration(r *http.Request, req store.RegistrationRequest) {
	admins, err := s.store.ListAdmins(r.Context())
	if err != nil {
		s.log.Warn("查询管理员失败，注册提醒未发送", "err", err)
		return
	}
	subject := fmt.Sprintf("MyMusicWebsite 新的注册申请：%s", req.Handle)
	text := fmt.Sprintf("有一条新的注册申请待审核：\n\n  用户 ID：%s\n  邮箱：%s\n  留言：%s\n\n请到后台「注册审核」处理。\n",
		req.Handle, req.Email, noteOrDash(req.Note))
	for _, admin := range admins {
		if admin.Email == "" {
			continue
		}
		s.log.Info("注册申请已推送给管理员", "admin", admin.Handle, "applicant", req.Handle)
		if !s.mail.Enabled() {
			continue
		}
		// 邮件失败不影响申请本身
		go func(to string) {
			if err := s.mail.Send(to, subject, text); err != nil {
				s.log.Warn("注册提醒邮件发送失败", "email", to, "err", err)
			}
		}(admin.Email)
	}
}

func noteOrDash(note *string) string {
	if note == nil || strings.TrimSpace(*note) == "" {
		return "（无）"
	}
	return *note
}

// allowRegisterAttempt 简单的内存限流：同一 IP 每小时 5 次。
func (s *Server) allowRegisterAttempt(ip string) bool {
	if ip == "" {
		return true
	}
	return s.registerLimiter.allow(ip, 5, 3600)
}

// handleListRegistrations 管理员查看申请列表。
func (s *Server) handleListRegistrations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status := strings.TrimSpace(q.Get("status"))
	if status != "" && status != "pending" && status != "approved" && status != "rejected" {
		writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "status 只能是 pending/approved/rejected")
		return
	}
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	items, total, err := s.store.ListRegistrations(r.Context(), status, page, pageSize)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	pending, _ := s.store.CountPendingRegistrations(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": total, "page": page, "page_size": pageSize,
		"pending": pending,
	})
}

// handlePendingRegistrations 只返回待审数量，供后台角标轮询。
func (s *Server) handlePendingRegistrations(w http.ResponseWriter, r *http.Request) {
	n, err := s.store.CountPendingRegistrations(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pending": n})
}

// handleApproveRegistration 通过申请：创建 active 用户。
func (s *Server) handleApproveRegistration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	req, err := s.store.GetRegistration(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "申请不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if req.Status != "pending" {
		writeProblem(w, http.StatusConflict, "该申请已处理", "状态："+req.Status)
		return
	}

	limit := int64(-1)
	if settings, err := s.store.GetSettings(r.Context()); err == nil {
		if v, ok := settings["default_upload_limit_bytes"].(float64); ok {
			limit = int64(v)
		}
	}

	// 不设密码：用邮箱验证码登录后自行设置（没配 SMTP 也能用，验证码会打印到日志）
	created, err := s.store.CreateUser(r.Context(), store.User{
		ID: uuid.NewString(), Handle: req.Handle, Email: req.Email,
		Role: "user", Status: "active", UploadLimitBytes: limit,
	}, "")
	if errors.Is(err, store.ErrConflict) {
		writeProblem(w, http.StatusConflict, "创建失败", "该用户 ID 或邮箱已被占用（可能已被其它申请占用）")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "创建失败", err.Error())
		return
	}

	actor := userFrom(r)
	if err := s.store.ReviewRegistration(r.Context(), id, "approved", "", actor.ID); err != nil {
		// 用户已建好但标记失败：回滚用户，避免状态不一致
		_ = s.store.DeleteUser(r.Context(), created.ID)
		writeProblem(w, http.StatusConflict, "处理失败", "申请状态已变化，请刷新后重试")
		return
	}

	s.store.InsertAudit(r.Context(), actor.ID, "registration.approve", "user", created.ID,
		map[string]any{"handle": created.Handle, "email": created.Email, "request": id},
		clientIP(r), r.UserAgent())
	if s.mail.Enabled() {
		go func() {
			text := fmt.Sprintf("你好 %s：\n\n你的注册申请已通过，可以用邮箱验证码登录：%s\n登录后可在「设置 → 账号」设置登录密码。\n\n—— MyMusicWebsite",
				created.Handle, created.Email)
			if err := s.mail.Send(created.Email, "MyMusicWebsite 注册申请已通过", text); err != nil {
				s.log.Warn("注册通过邮件发送失败", "email", created.Email, "err", err)
			}
		}()
	}
	writeJSON(w, http.StatusOK, map[string]any{"request": "approved", "user": created})
}

// handleRejectRegistration 拒绝申请。
func (s *Server) handleRejectRegistration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Reason string `json:"reason"`
	}
	_ = decodeJSON(r, &body) // 理由可选，解析失败按空处理

	reason := strings.TrimSpace(body.Reason)
	if len(reason) > 200 {
		reason = reason[:200]
	}
	actor := userFrom(r)
	err := s.store.ReviewRegistration(r.Context(), id, "rejected", reason, actor.ID)
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "申请不存在", "")
		return
	}
	if errors.Is(err, store.ErrConflict) {
		writeProblem(w, http.StatusConflict, "该申请已处理", "请刷新后重试")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "处理失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), actor.ID, "registration.reject", "registration_request", id,
		map[string]any{"reason": reason}, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, map[string]any{"request": "rejected"})
}
