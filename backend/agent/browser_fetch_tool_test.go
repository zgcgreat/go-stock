package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/tool"
)

// browser_fetch_tool_test.go — 043 Wave4 浏览器工具的纯逻辑测试。
// 不启动真实浏览器（依赖环境），仅验证：URL 安全校验、动作白名单解析、
// 工具 Info 元信息。真实 chromedp 执行在集成环境验证。

func TestBrowserFetchURLValidation043(t *testing.T) {
	cases := []struct {
		url     string
		wantErr bool
	}{
		{"https://example.com/page", false},
		{"http://news.cn/article", false},
		{"", true},
		{"file:///etc/passwd", true},
		{"javascript:alert(1)", true},
		{"https://user:pass@example.com", true},
		{"example.com/no-scheme", true},
		{"ftp://example.com", true},
	}
	for _, tc := range cases {
		err := validateBrowserURL(tc.url)
		if tc.wantErr && err == nil {
			t.Errorf("validateBrowserURL(%q) 应报错但未报错", tc.url)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("validateBrowserURL(%q) 不应报错，实际: %v", tc.url, err)
		}
	}
}

func TestBrowserFetchActions043(t *testing.T) {
	// 正常三类动作
	actions, err := buildBrowserActions(`[{"op":"wait","selector":"#content"},{"op":"click","selector":".more"},{"op":"type","selector":"input","value":"hello"}]`)
	if err != nil {
		t.Fatalf("动作解析失败: %v", err)
	}
	if len(actions) != 3 {
		t.Fatalf("期望 3 个动作，实际 %d", len(actions))
	}

	// 空动作
	actions, err = buildBrowserActions("")
	if err != nil || len(actions) != 0 {
		t.Fatalf("空动作应返回 0 个，实际 %d err=%v", len(actions), err)
	}

	// 未知 op 被忽略
	actions, err = buildBrowserActions(`[{"op":"evil","selector":"body"},{"op":"wait","selector":"#ok"}]`)
	if err != nil {
		t.Fatalf("动作解析失败: %v", err)
	}
	if len(actions) != 1 {
		t.Fatalf("未知 op 应被忽略，期望 1 个动作，实际 %d", len(actions))
	}

	// 超过上限
	tooMany := `[` + strings.Repeat(`{"op":"wait","selector":"a"},`, 9) + `{"op":"wait","selector":"a"}]`
	if _, err := buildBrowserActions(tooMany); err == nil {
		t.Fatal("超过动作上限应报错")
	}
}

func TestBrowserFetchToolInfo043(t *testing.T) {
	tl := NewBrowserFetchTool()
	info, err := tl.Info(context.Background())
	if err != nil {
		t.Fatalf("Info 失败: %v", err)
	}
	if info.Name != "BrowserFetch" {
		t.Fatalf("工具名应为 BrowserFetch，实际 %s", info.Name)
	}
	if !strings.Contains(info.Desc, "降级") {
		t.Fatal("工具描述必须说明降级行为")
	}
}

// TestBrowserFetchInvalidURLReturnsError043 锁定 Phase6 M2：参数错误必须返回 error，
// 禁止把失败包装成正文静默注入 LLM。
func TestBrowserFetchInvalidURLReturnsError043(t *testing.T) {
	tl := NewBrowserFetchTool()
	invokable, ok := tl.(tool.InvokableTool)
	if !ok {
		t.Fatal("BrowserFetch 必须实现 tool.InvokableTool")
	}
	_, err := invokable.InvokableRun(context.Background(), `{"url":"file:///etc/passwd"}`)
	if err == nil {
		t.Fatal("非法 URL 必须返回 error（禁止吞错，Phase6 M2）")
	}
	_, err = invokable.InvokableRun(context.Background(), `{"url":""}`)
	if err == nil {
		t.Fatal("空 URL 必须返回 error")
	}
}

// TestBrowserFetchUtf8Truncate043 锁定 Phase6 m1：截断不破坏 UTF-8。
func TestBrowserFetchUtf8Truncate043(t *testing.T) {
	content := strings.Repeat("中文内容测试", 10000)
	out := safeTruncateString(content, browserFetchMaxOutputChars)
	if !strings.HasPrefix(content, out[:len(out)-len("...(已截断)")]) {
		t.Fatal("截断结果必须是原文前缀")
	}
	// 不应出现 UTF-8 替换符
	if strings.ContainsRune(out, '\uFFFD') {
		t.Fatal("截断不应产生非法 UTF-8 替换符")
	}
}
