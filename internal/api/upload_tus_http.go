package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func (s *Server) handleTusPost(w http.ResponseWriter, r *http.Request) {
	if s.tus == nil {
		writeProblem(w, http.StatusServiceUnavailable, "上传服务不可用", "tus 处理器未初始化")
		return
	}
	// 兜底改写 Location：即便代理头不规范，也保证返回的上传地址与客户端访问的
	// 协议/主机一致，避免 https 页面拿到 http:// 地址被浏览器按混合内容拦掉。
	s.tus.PostFile(&locationRewriter{ResponseWriter: w, base: absoluteBaseURL(r)}, r)
}

// locationRewriter 把响应里的 Location 改写成「客户端访问本站点用的协议 + 主机」。
// 典型场景：站点在 Caddy/Nginx 后面走 HTTPS，而后端只看到 http。
type locationRewriter struct {
	http.ResponseWriter
	base  string
	wrote bool
}

func (l *locationRewriter) rewrite() {
	loc := l.Header().Get("Location")
	if loc == "" || l.base == "" {
		return
	}
	parsed, err := url.Parse(loc)
	if err != nil {
		return
	}
	base, err := url.Parse(l.base)
	if err != nil {
		return
	}
	parsed.Scheme = base.Scheme
	parsed.Host = base.Host
	l.Header().Set("Location", parsed.String())
}

func (l *locationRewriter) WriteHeader(code int) {
	if l.wrote {
		return
	}
	l.wrote = true
	l.rewrite()
	l.ResponseWriter.WriteHeader(code)
}

func (l *locationRewriter) Write(p []byte) (int, error) {
	if !l.wrote {
		l.WriteHeader(http.StatusOK)
	}
	return l.ResponseWriter.Write(p)
}

// Unwrap 让 http.ResponseController 能拿到原始 writer。
func (l *locationRewriter) Unwrap() http.ResponseWriter { return l.ResponseWriter }

// handleTusHead 查询上传进度。
//
// 这里刻意不调用 tusd 的 HeadFile：tusd 的 HEAD 也要拿 upload 锁，
// 而上一次 PATCH 如果在弱网下还在等 body（最长 NetworkTimeout），锁不会释放，
// HEAD 就会被阻塞到超时——浏览器侧看到的是
// "failed to resume upload ... response code: n/a"（请求根本没拿到响应）。
// 改为直接读磁盘上的分片文件大小 + .info 里的总长度来回答，无锁、即时返回。
func (s *Server) handleTusHead(w http.ResponseWriter, r *http.Request) {
	if !s.tusOwned(w, r) {
		return
	}
	id := r.PathValue("id")
	state, err := s.loadUploadState(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "上传会话不存在", "可能已过期或已被取消")
		return
	}

	// 已完成的上传：偏移等于总长度，客户端会直接收尾
	if state.State == "completed" {
		total := strconv.FormatInt(state.ReceivedBytes, 10)
		w.Header().Set("Tus-Resumable", tusVersion)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Upload-Offset", total)
		w.Header().Set("Upload-Length", total)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// .info 里存着创建时声明的总长度
	total := int64(0)
	if raw, err := os.ReadFile(filepath.Join(s.uploadTmp, id+".info")); err == nil {
		var info struct {
			Size   int64 `json:"Size"`
			Offset int64 `json:"Offset"`
		}
		if json.Unmarshal(raw, &info) == nil {
			total = info.Size
		}
	}
	// filestore 把分片写在 <tmp>/<id>（无后缀），追加写入，文件大小就是已接收字节数
	offset := int64(0)
	if st, err := os.Stat(filepath.Join(s.uploadTmp, id)); err == nil {
		offset = st.Size()
	}
	if total == 0 && offset == 0 {
		// 磁盘上已经没有数据（可能被清理），交回 tusd 处理以得到规范响应
		s.tus.HeadFile(w, tusSubPath(r))
		return
	}

	w.Header().Set("Tus-Resumable", tusVersion)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Upload-Offset", strconv.FormatInt(offset, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(total, 10))
	w.WriteHeader(http.StatusNoContent)
}

// handleTusPatch 追加分片。
//
// 同时接受 PATCH 与「POST + X-HTTP-Method-Override: PATCH」两种形式：
// 有些反向代理/WAF 会直接拦掉 PATCH 方法，客户端改用 POST 就能穿过。
func (s *Server) handleTusPatch(w http.ResponseWriter, r *http.Request) {
	if overridden := r.Header.Get("X-HTTP-Method-Override"); overridden != "" && r.Method != overridden {
		// 只允许覆盖成 PATCH（避免被用来改写成 DELETE 之类）
		if strings.EqualFold(overridden, http.MethodPatch) {
			r.Method = http.MethodPatch
		} else {
			writeProblem(w, http.StatusBadRequest, "不支持的方法覆盖", "只允许覆盖为 PATCH")
			return
		}
	}
	if !s.tusOwned(w, r) {
		return
	}
	s.tus.PatchFile(w, tusSubPath(r))
}

func (s *Server) handleTusDelete(w http.ResponseWriter, r *http.Request) {
	if !s.tusOwned(w, r) {
		return
	}
	id := r.PathValue("id")
	s.tus.DelFile(w, tusSubPath(r))
	_ = s.kv.Del(r.Context(), "upload:"+id)
}

// tusSubPath 把 /api/media/uploads/{id} 改写成 /{id}：
// tusd 的 UnroutedHandler 要求传入的路径已经剥掉 BasePath，否则会把整段当上传 ID。
func tusSubPath(r *http.Request) *http.Request {
	id := r.PathValue("id")
	r2 := r.Clone(r.Context())
	r2.URL.Path = "/" + id
	return r2
}

// tusOwned 校验上传会话存在且归属当前用户（或调用方是管理员）。
func (s *Server) tusOwned(w http.ResponseWriter, r *http.Request) bool {
	id := r.PathValue("id")
	u := userFrom(r)
	state, err := s.loadUploadState(r.Context(), id)
	if err != nil {
		// 弱网排障：HEAD/PATCH 落到这里时说明上传会话已不在（过期/被清理/换了实例）
		s.log.Warn("tus 上传会话不存在", "method", r.Method, "upload_id", id,
			"ua", r.UserAgent(), "host", r.Host)
		writeProblem(w, http.StatusNotFound, "上传会话不存在", "可能已过期或已被取消")
		return false
	}
	if u == nil || (state.OwnerID != "" && state.OwnerID != u.ID && u.Role != "admin") {
		writeProblem(w, http.StatusForbidden, "无权限", "该上传会话不属于当前账号")
		return false
	}
	return true
}
