package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/lyy1119/MyMusicWebsite/internal/auth"
	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

type userPage struct {
	Items    []store.User `json:"items"`
	Total    int64        `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"page_size"`
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	page, size := pagination(r, 20)
	q := r.URL.Query()
	items, total, err := s.store.ListUsers(r.Context(), store.UserFilter{
		Query:    strings.TrimSpace(q.Get("q")),
		Role:     strings.TrimSpace(q.Get("role")),
		Status:   strings.TrimSpace(q.Get("status")),
		Page:     page,
		PageSize: size,
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, userPage{Items: items, Total: total, Page: page, PageSize: size})
}

func (s *Server) handleGetUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.store.GetUser(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "用户不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// handleCreateUser 管理员建号：不设密码，账号处于 pending，用户首次须用邮箱验证码登录。
func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Handle           string  `json:"handle"`
		Email            string  `json:"email"`
		Role             string  `json:"role"`
		DisplayName      *string `json:"display_name"`
		UploadLimitBytes *int64  `json:"upload_limit_bytes"`
		// Password 可选：管理员可以直接设初始登录密码；
		// 留空则该账号只能用邮箱验证码登录，之后自行设置密码
		Password *string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}
	body.Handle = strings.TrimSpace(body.Handle)
	body.Email = strings.ToLower(strings.TrimSpace(body.Email))
	if body.Role == "" {
		body.Role = "audience"
	}

	fields := []fieldErr{}
	if !handleRe.MatchString(body.Handle) {
		fields = append(fields, fieldErr{Field: "handle", Code: "invalid", Message: "2-32 位字母、数字、下划线或短横线"})
	}
	if !validEmail(body.Email) {
		fields = append(fields, fieldErr{Field: "email", Code: "invalid", Message: "邮箱格式不正确"})
	}
	if body.Role != "admin" && body.Role != "user" && body.Role != "audience" {
		fields = append(fields, fieldErr{Field: "role", Code: "invalid", Message: "只能是 admin、user 或 audience"})
	}
	if len(fields) > 0 {
		writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "请检查字段", fields)
		return
	}

	// 配额：听众恒为 0；其余取显式值，缺省用站点默认。
	limit := int64(-1)
	if body.Role == "audience" {
		limit = 0
	} else if body.UploadLimitBytes != nil {
		limit = *body.UploadLimitBytes
	} else if settings, err := s.store.GetSettings(r.Context()); err == nil {
		if v, ok := settings["default_upload_limit_bytes"].(float64); ok {
			limit = int64(v)
		}
	}
	if limit < -1 {
		writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "配额不能小于 -1",
			[]fieldErr{{Field: "upload_limit_bytes", Code: "invalid", Message: "最小为 -1"}})
		return
	}

	// 密码：给了就设（8-128 位），没给就留空（只能邮箱验证码登录）
	var passwordHash string
	if body.Password != nil && strings.TrimSpace(*body.Password) != "" {
		if len(*body.Password) < 8 || len(*body.Password) > 128 {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "密码长度需在 8-128 位",
				[]fieldErr{{Field: "password", Code: "invalid", Message: "8-128 位"}})
			return
		}
		hash, err := auth.HashPassword(*body.Password)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "密码处理失败", err.Error())
			return
		}
		passwordHash = hash
	}

	created, err := s.store.CreateUser(r.Context(), store.User{
		ID: uuid.NewString(), Handle: body.Handle, Email: body.Email,
		DisplayName: body.DisplayName, Role: body.Role, Status: "pending",
		UploadLimitBytes: limit,
	}, passwordHash)
	if errors.Is(err, store.ErrConflict) {
		writeProblem(w, http.StatusConflict, "用户已存在", "该用户 ID 或邮箱已被占用")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "创建失败", err.Error())
		return
	}

	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "user.create", "user", created.ID,
		map[string]any{
			"handle": created.Handle, "email": created.Email, "role": created.Role,
			"password_set": passwordHash != "",
		}, clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	current, err := s.store.GetUser(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "用户不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}

	var body struct {
		DisplayName      *string `json:"display_name"`
		Role             *string `json:"role"`
		Status           *string `json:"status"`
		UploadLimitBytes *int64  `json:"upload_limit_bytes"`
		// Email 管理员可直接改用户邮箱
		Email *string `json:"email"`
		// PasswordChangeLocked 禁止该用户自助修改密码
		PasswordChangeLocked *bool `json:"password_change_locked"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "请求格式错误", err.Error())
		return
	}

	patch := store.UserPatch{DisplayName: body.DisplayName}
	if body.PasswordChangeLocked != nil {
		patch.PasswordChangeLocked = body.PasswordChangeLocked
	}
	if body.Email != nil {
		email := strings.ToLower(strings.TrimSpace(*body.Email))
		if !validEmail(email) {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "邮箱格式不正确",
				[]fieldErr{{Field: "email", Code: "invalid", Message: "格式不合法"}})
			return
		}
		patch.Email = &email
	}
	if body.Role != nil {
		if *body.Role != "admin" && *body.Role != "user" && *body.Role != "audience" {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "角色不合法",
				[]fieldErr{{Field: "role", Code: "invalid", Message: "只能是 admin、user 或 audience"}})
			return
		}
		if current.Role == "admin" && *body.Role != "admin" {
			if n, _ := s.store.CountAdmins(r.Context()); n <= 1 {
				writeProblem(w, http.StatusConflict, "不能降级最后一个管理员", "请先增设另一位管理员")
				return
			}
		}
		patch.Role = body.Role
		if *body.Role == "audience" {
			zero := int64(0)
			patch.UploadLimitBytes = &zero
		}
	}
	if body.Status != nil {
		if *body.Status != "active" && *body.Status != "suspended" && *body.Status != "pending" {
			writeProblemFields(w, http.StatusUnprocessableEntity, "参数校验失败", "状态不合法",
				[]fieldErr{{Field: "status", Code: "invalid", Message: "只能是 active、suspended 或 pending"}})
			return
		}
		patch.Status = body.Status
	}
	if body.UploadLimitBytes != nil {
		if *body.UploadLimitBytes < -1 {
			writeProblem(w, http.StatusUnprocessableEntity, "参数校验失败", "配额不能小于 -1")
			return
		}
		patch.UploadLimitBytes = body.UploadLimitBytes
	}

	updated, err := s.store.UpdateUser(r.Context(), id, patch)
	if errors.Is(err, store.ErrConflict) {
		writeProblem(w, http.StatusConflict, "邮箱已被占用", "换一个邮箱试试")
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "用户不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "更新失败", err.Error())
		return
	}

	actor := userFrom(r)
	s.store.InsertAudit(r.Context(), actor.ID, "user.update", "user", id,
		map[string]any{"role": updated.Role, "status": updated.Status, "upload_limit_bytes": updated.UploadLimitBytes},
		clientIP(r), r.UserAgent())
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	actor := userFrom(r)
	if id == actor.ID {
		writeProblem(w, http.StatusConflict, "不能删除自己", "请用其他管理员账号操作")
		return
	}
	target, err := s.store.GetUser(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "用户不存在", "")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "查询失败", err.Error())
		return
	}
	if target.Role == "admin" {
		if n, _ := s.store.CountAdmins(r.Context()); n <= 1 {
			writeProblem(w, http.StatusConflict, "不能删除最后一个管理员", "")
			return
		}
	}
	if err := s.store.DeleteUser(r.Context(), id); err != nil {
		writeProblem(w, http.StatusInternalServerError, "删除失败", err.Error())
		return
	}
	s.store.InsertAudit(r.Context(), actor.ID, "user.delete", "user", id,
		map[string]any{"handle": target.Handle, "email": target.Email}, clientIP(r), r.UserAgent())
	w.WriteHeader(http.StatusNoContent)
}
