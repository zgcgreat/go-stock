package handlers

// plaza_proxy_path_test.go — 014 批次 T18（AC-23）的路径穿越防护测试。
//
// 广场代理把前端传入的 path 直接拼到 apiBase 后面，若不校验，
// `../` 可以跳出 base 的路径前缀去访问广场服务的未授权端点。

import "testing"

func TestSanitizePlazaProxyPathRejectsTraversal(t *testing.T) {
	bad := []string{
		"../secret",
		"/../secret",
		"../../etc/passwd",
		"prompts/../../admin",
		"..",
		"prompts/..",
		"prompts/../",
		`\..\secret`,
		`prompts\..\..\admin`,
		"%2e%2e/secret",
		"prompts/%2e%2e/admin",
	}
	for _, p := range bad {
		if got, ok := sanitizePlazaProxyPath(p); ok {
			t.Errorf("AC-23 未满足：路径 %q 应被拒绝，却归一化为 %q", p, got)
		}
	}
}

func TestSanitizePlazaProxyPathAcceptsNormalPaths(t *testing.T) {
	cases := map[string]string{
		"":                  "/",
		"/":                 "/",
		"prompts":           "/prompts",
		"/prompts":          "/prompts",
		"/prompts/list":     "/prompts/list",
		"/prompts//list":    "/prompts/list",
		"/prompts/./list":   "/prompts/list",
		"/prompts/cat/1":    "/prompts/cat/1",
		"/api/v1/prompts":   "/api/v1/prompts",
		"/prompts?page=1":   "/prompts?page=1",
		"/prompts%20final": "/prompts%20final",
	}
	for in, want := range cases {
		got, ok := sanitizePlazaProxyPath(in)
		if !ok {
			t.Errorf("路径 %q 不应被拒绝", in)
			continue
		}
		if got != want {
			t.Errorf("路径 %q 归一化错误：期望 %q，实际 %q", in, want, got)
		}
	}
}

func TestPathWithinBase(t *testing.T) {
	cases := []struct {
		target string
		base   string
		want   bool
	}{
		{target: "/api/prompts", base: "/api", want: true},
		{target: "/api", base: "/api", want: true},
		{target: "/api/v1/x", base: "/api/", want: true},
		{target: "/api/v1/x", base: "", want: true},
		{target: "/api/v1/x", base: "/", want: true},
		{target: "/apixyz", base: "/api", want: false},
		{target: "/other/x", base: "/api", want: false},
		{target: "/", base: "/api", want: false},
	}
	for _, c := range cases {
		if got := pathWithinBase(c.target, c.base); got != c.want {
			t.Errorf("pathWithinBase(%q, %q) = %v，期望 %v", c.target, c.base, got, c.want)
		}
	}
}
