package handlers

// plaza_proxy_path_variants_test.go — 014 批次 F24（EDGE-08）的路径编码变体矩阵测试。
//
// EDGE-08 的实测结论：原实现只解码一轮、只拒绝「段等于 ..」，
// 12 种编码变体被放行，其中 6 种归一化结果仍含 `..` 前缀：
//
//	/..%252f  /..;  /..%00  /..／  /..%c1%1c  /..\x00
//
// 当时靠第二道防线 pathWithinBase 才没穿出去，但那只保证「发出去的字符串」安全，
// 不保证「上游解码后的路径」安全 —— 上游若做二次 URL 解码，
// `/api/..%252f` 在上游看到的就是 `/api/../`，可跳出 base 前缀。
//
// 本测试把 12 种变体固化为拒绝用例，并同时锁住「合法路径不被误伤」。

import "testing"

func TestSanitizePlazaProxyPathRejectsEncodingVariants(t *testing.T) {
	// EDGE-08 实测被放行的 12 种变体 + 原始报告中列出的其余危险形态。
	variants := []string{
		"....//",
		"..;/",
		"..%252f",               // 双重编码
		"..%00",                 // NUL 截断
		"..%c0%af",              // overlong UTF-8 斜杠
		"..%ef%bc%8f",           // 全角斜杠
		"..%c1%1c",              // overlong UTF-8 反斜杠
		"..\\x00/",              // 反斜杠 + NUL
		"..%ef%bc%8e%ef%bc%8e/", // 全角双点
		"prompts/..;/admin",
		"....//....//admin",
		"..././",
		// 补充：多轮编码与混合形态
		"..%25252f",
		"prompts/%2e%2e%2fadmin",
		"%2e%2e%252fadmin",
		"prompts/..%00/../admin",
		"..%2f..%2fadmin",
	}
	for _, p := range variants {
		got, ok := sanitizePlazaProxyPath(p)
		if ok {
			t.Errorf("EDGE-08 未满足：编码变体 %q 应被拒绝，却归一化为 %q", p, got)
		}
	}
}

func TestSanitizePlazaProxyPathVariantsAllRejected(t *testing.T) {
	// 逐个断言归一化结果中不含任何 ".." 前缀残留
	// （即便未来实现改动导致某些变体被放行，也不允许残留穿越语义）。
	variants := []string{
		"....//", "..;/", "..%252f", "..%00", "..%c0%af",
		"..%ef%bc%8f", "..%c1%1c", "..\\x00/", "..%ef%bc%8e%ef%bc%8e/",
		"prompts/..;/admin", "....//....//admin", "..././",
	}
	for _, p := range variants {
		got, ok := sanitizePlazaProxyPath(p)
		if !ok {
			continue
		}
		for _, seg := range splitPathSegments(got) {
			if len(seg) >= 2 && seg[:2] == ".." {
				t.Errorf("归一化结果 %q（来自 %q）残留 '..' 前缀段 %q", got, p, seg)
			}
		}
	}
}

func splitPathSegments(p string) []string {
	var out []string
	cur := ""
	for _, r := range p {
		if r == '/' {
			if cur != "" {
				out = append(out, cur)
			}
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func TestSanitizePlazaProxyPathStillAcceptsEncodedSpaces(t *testing.T) {
	// 合法路径（含 URL 编码的空格）不得被 '%' 残留检查误伤。
	cases := map[string]string{
		"/prompts%20final": "/prompts%20final",
		"/api/v1/prompts":  "/api/v1/prompts",
		"/prompts/list":    "/prompts/list",
		"/prompts/cat/1":   "/prompts/cat/1",
		"/prompts?page=1":  "/prompts?page=1",
	}
	for in, want := range cases {
		got, ok := sanitizePlazaProxyPath(in)
		if !ok {
			t.Errorf("合法路径 %q 被误拒", in)
			continue
		}
		if got != want {
			t.Errorf("路径 %q 归一化错误：期望 %q，实际 %q", in, want, got)
		}
	}
}
