package api

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lyy1119/MyMusicWebsite/internal/store"
)

// doMultipart 发一个 multipart 直传请求。
func (e *testEnv) doMultipart(path, field, filename string, content []byte, token string) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile(field, filename)
	if err != nil {
		e.t.Fatalf("create form file: %v", err)
	}
	if _, err := fw.Write(content); err != nil {
		e.t.Fatalf("写表单: %v", err)
	}
	if err := w.Close(); err != nil {
		e.t.Fatalf("close writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

// TestSmallUploadAndDedupe 验证小文件直传、类型识别与秒传去重。
func TestSmallUploadAndDedupe(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-up", "upuser", "up@example.com", "user", "pass12345")
	tok := env.login("upuser", "pass12345")

	content := append([]byte("ID3"), bytes.Repeat([]byte("a"), 2048)...)

	rec := env.doMultipart("/api/media/upload", "file", "song.mp3", content, tok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("直传应 201，实际 %d %s", rec.Code, rec.Body.String())
	}
	first := decodeJSONBody(t, rec.Body.Bytes())
	file1 := first["file"].(map[string]any)
	if file1["kind"] != "audio" {
		t.Fatalf("应按扩展名识别为 audio: %v", file1["kind"])
	}
	if first["deduplicated"] != false {
		t.Fatalf("首次上传不应标记秒传: %v", first["deduplicated"])
	}

	// 相同内容再传一次：命中 SHA-256，直接复用
	rec = env.doMultipart("/api/media/upload", "file", "song-copy.mp3", content, tok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("重复上传应 201，实际 %d %s", rec.Code, rec.Body.String())
	}
	second := decodeJSONBody(t, rec.Body.Bytes())
	file2 := second["file"].(map[string]any)
	if second["deduplicated"] != true {
		t.Fatalf("相同内容应标记秒传: %v", second["deduplicated"])
	}
	if file1["id"] != file2["id"] {
		t.Fatalf("秒传应复用同一文件: %v vs %v", file1["id"], file2["id"])
	}

	// 配额：重复上传不应重复计费
	me := decodeJSONBody(t, env.do(http.MethodGet, "/api/me", nil, tok).Body.Bytes())
	quota := me["quota"].(map[string]any)
	if used, _ := quota["used_bytes"].(float64); int64(used) != int64(len(content)) {
		t.Fatalf("配额应只计一次 %d 字节，实际 %v", len(content), quota["used_bytes"])
	}
}

// TestSmallUploadRejectsNonMultipart 验证直传必须用 multipart（否则提示会误导）。
func TestSmallUploadRejectsNonMultipart(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-up2", "upuser2", "up2@example.com", "user", "pass12345")
	tok := env.login("upuser2", "pass12345")

	rec := env.do(http.MethodPost, "/api/media/upload", map[string]string{"file": "x"}, tok)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非 multipart 应 400，实际 %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "multipart") {
		t.Fatalf("错误信息应提示 multipart: %s", rec.Body.String())
	}
}

// TestUploadBlockedByZeroQuota 验证上传配额为 0 的账号不能上传（听众功能改由上传配额控制）。
func TestUploadBlockedByZeroQuota(t *testing.T) {
	env := newTestEnv(t)
	u := env.mkUser("u-zero", "zerouser", "zero@example.com", "user", "pass12345")
	zero := int64(0)
	if _, err := env.st.UpdateUser(context.Background(), u.ID, store.UserPatch{UploadLimitBytes: &zero}); err != nil {
		t.Fatalf("set quota: %v", err)
	}
	tok := env.login("zerouser", "pass12345")

	rec := env.doMultipart("/api/media/upload", "file", "x.mp3", []byte("abc"), tok)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("配额 0 上传应 413，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestTusResultEndpoint 验证 tus 收尾后的文件可查询，且会话归属校验生效。
func TestTusResultEndpoint(t *testing.T) {
	env := newTestEnv(t)
	env.mkUser("u-tus2", "tususer2", "tus2@example.com", "user", "pass12345")
	env.mkUser("u-tus3", "tususer3", "tus3@example.com", "user", "pass12345")
	tok := env.login("tususer2", "pass12345")
	otherTok := env.login("tususer3", "pass12345")

	body := bytes.Repeat([]byte("z"), 4096)
	rec := env.tusRequest(http.MethodPost, "/api/media/uploads", nil, tok, map[string]string{
		"Upload-Length":   "4096",
		"Upload-Metadata": "filename " + b64("done.mp3") + ",kind_hint " + b64("audio"),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建会话应 201，实际 %d %s", rec.Code, rec.Body.String())
	}
	path := strings.TrimPrefix(rec.Header().Get("Location"), "http://example.com")

	if rec := env.tusRequest(http.MethodPatch, path, body, tok, map[string]string{
		"Upload-Offset": "0",
		"Content-Type":  "application/offset+octet-stream",
	}); rec.Code != http.StatusNoContent {
		t.Fatalf("PATCH 应 204，实际 %d %s", rec.Code, rec.Body.String())
	}

	uploadID := path[strings.LastIndex(path, "/")+1:]

	// 别人不能查我的上传结果
	if rec := env.do(http.MethodGet, "/api/media/uploads/"+uploadID+"/result", nil, otherTok); rec.Code != http.StatusForbidden {
		t.Fatalf("他人查询应 403，实际 %d", rec.Code)
	}

	rec = env.do(http.MethodGet, "/api/media/uploads/"+uploadID+"/result", nil, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("查询结果应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	body2 := decodeJSONBody(t, rec.Body.Bytes())
	file, ok := body2["file"].(map[string]any)
	if !ok {
		t.Fatalf("结果应包含 file: %v", body2)
	}
	if size, _ := file["size_bytes"].(float64); int64(size) != 4096 {
		t.Fatalf("文件大小应为 4096，实际 %v", file["size_bytes"])
	}
	// 落盘文件应真实存在且大小一致
	abs := filepath.Join(env.srv.cfg.MediaRoot, mustStoragePath(t, env, file["id"].(string)))
	st, err := os.Stat(abs)
	if err != nil {
		t.Fatalf("媒体文件应已落盘: %v", err)
	}
	if st.Size() != 4096 {
		t.Fatalf("落盘大小应为 4096，实际 %d", st.Size())
	}
}

// mustStoragePath 从库里取存储路径（接口不返回该字段）。
func mustStoragePath(t *testing.T, env *testEnv, fileID string) string {
	t.Helper()
	f, err := env.st.GetFile(t.Context(), fileID)
	if err != nil {
		t.Fatalf("get file: %v", err)
	}
	return f.StoragePath
}
