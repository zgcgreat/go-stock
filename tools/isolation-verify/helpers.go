// helpers.go —— 验证器用到的通用小工具（JSON 解包、假 LLM 服务、迁移重跑等）。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"

	"golang.org/x/crypto/bcrypt"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"go-stock/internal/webserver"
)

// jsonMap 把响应体解析成 JSON 对象。
func jsonMap(body []byte) (map[string]any, error) {
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, fmt.Errorf("响应不是 JSON 对象: %w（内容: %s）", err, truncate(string(body), 200))
	}
	return obj, nil
}

// jsonCode 取响应里的 code 字段（gin.H{"code":0,...} 约定）；没有则返回 -1。
func jsonCode(body []byte) int {
	obj, err := jsonMap(body)
	if err != nil {
		return -1
	}
	if v, ok := obj["code"].(float64); ok {
		return int(v)
	}
	return -1
}

// dataLayer 取 {code,message,data} 里的 data 对象。
func dataLayer(body []byte) (map[string]any, error) {
	obj, err := jsonMap(body)
	if err != nil {
		return nil, err
	}
	data, ok := obj["data"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("响应里没有 data 对象层（内容: %s）", truncate(string(body), 200))
	}
	return data, nil
}

// bcryptHash 生成密码哈希。
func bcryptHash(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

// createUserRow 直接在库里建用户（返回 id）。
func createUserRow(username, email, hash, role string) (uint, error) {
	u := &models.User{
		Username:    username,
		Email:       email,
		Password:    hash,
		DisplayName: username,
		Role:        role,
		IsActive:    true,
	}
	if err := db.Dao.Create(u).Error; err != nil {
		return 0, err
	}
	return u.ID, nil
}

// migrateAgain 重复执行一次迁移（验证幂等）。
func migrateAgain() error {
	webserver.MigrateAllTables()
	return nil
}

// skipError 表示「跳过」而非「失败」。
type skipError struct{ msg string }

func (s *skipError) Error() string { return s.msg }

// errSkip 构造一个跳过信号。
func errSkip(msg string) error { return &skipError{msg: msg} }

// jsonMessage 取响应里的 message 字段。
func jsonMessage(body []byte) string {
	obj, err := jsonMap(body)
	if err != nil {
		return ""
	}
	if v, ok := obj["message"].(string); ok {
		return v
	}
	return ""
}

// debugDump 在设置 IV_DEBUG=1 时把响应体打到 stdout（定位断言为何没生效）。
func debugDump(tag string, status int, body []byte) {
	if os.Getenv("IV_DEBUG") == "" {
		return
	}
	fmt.Printf("[IV_DEBUG] %s → HTTP %d body=%s\n", tag, status, truncate(string(body), 600))
}

// ---------------------------------------------------------------------------
// 假 LLM 服务
// ---------------------------------------------------------------------------

// fakeLLM 是一个最小化的 OpenAI 兼容端点，只做两件事：
//  1. 把收到的请求体记录下来（供断言「素材里有没有别人的数据」）；
//  2. 返回一个合法的 SSE 响应，避免调用方长时间挂起。
type fakeLLM struct {
	srv *httptest.Server

	mu       sync.Mutex
	requests [][]byte
}

func newFakeLLM() *fakeLLM {
	f := &fakeLLM{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.requests = append(f.requests, body)
		f.mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		// 返回一段最小画像文本，格式对齐 validateGeneratedProfile 的要求
		chunk := map[string]any{
			"choices": []any{map[string]any{
				"delta": map[string]any{"content": "- 关注市场：A股\n- 关注板块：白酒\n"},
			}},
		}
		buf, _ := json.Marshal(chunk)
		_, _ = w.Write([]byte("data: " + string(buf) + "\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	return f
}

func (f *fakeLLM) URL() string { return f.srv.URL }

func (f *fakeLLM) Close() { f.srv.Close() }

// LastBody 返回最后一次收到的请求体。
func (f *fakeLLM) LastBody() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		return nil
	}
	return f.requests[len(f.requests)-1]
}

// RequestCount 返回已收到的请求数。
func (f *fakeLLM) RequestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

var _ = bytes.NewReader
var _ = os.Getenv
