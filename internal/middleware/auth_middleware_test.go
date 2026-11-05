package middleware

// auth_middleware_test.go — 014 批次 F21/F22 的回归测试。
//
// 覆盖：
//   F21（EDGE-09）吊销令牌黑名单的周期清扫 —— 过期条目不得永久驻留内存；
//   F22（EDGE-12）GetUserIDFromContext 的负数防御 —— 负数绝不环绕成巨大的 uint。

import (
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestSweepRevokedTokensRemovesExpiredEntries(t *testing.T) {
	// 清空可能存在的残留，保证断言只针对本次写入的条目。
	revokedTokens.Range(func(k, _ any) bool {
		revokedTokens.Delete(k)
		return true
	})

	now := time.Now()
	RevokeToken("expired-jti", now.Add(-time.Minute)) // 已过期 → 应被清掉
	RevokeToken("valid-jti", now.Add(time.Hour))      // 未过期 → 必须保留
	// 类型异常条目：RevokeToken 只接受 time.Time，这里直接注入模拟外部写入的坏数据。
	revokedTokens.Store("bad-type-jti", "not-a-time") // 类型异常 → 必须清掉

	if !IsTokenRevoked("valid-jti") {
		t.Fatal("未过期的吊销条目不应被判为未吊销")
	}

	// 注意：不要在此之前调用 IsTokenRevoked("expired-jti") —— 它内部会做惰性删除，
	// 会把「周期清扫是否清理了过期条目」这个断言提前消耗掉（惰性清理 vs 周期清扫是两条路径）。
	removed := sweepRevokedTokens()
	if removed != 2 {
		t.Errorf("清扫应移除 2 条（已过期 + 类型异常），实际移除 %d 条", removed)
	}

	if IsTokenRevoked("expired-jti") {
		t.Error("已过期的条目应被判为未吊销（JWT 自身也已过期）")
	}
	if _, ok := revokedTokens.Load("expired-jti"); ok {
		t.Error("已过期条目清扫后仍驻留内存")
	}
	if _, ok := revokedTokens.Load("bad-type-jti"); ok {
		t.Error("类型异常条目清扫后仍驻留内存")
	}
	if _, ok := revokedTokens.Load("valid-jti"); !ok {
		t.Error("未过期条目被误删 —— 会导致仍在有效期内的 token 提前失效")
	}
}

func TestSweepRevokedTokensIsIdempotent(t *testing.T) {
	revokedTokens.Range(func(k, _ any) bool {
		revokedTokens.Delete(k)
		return true
	})

	RevokeToken("x", time.Now().Add(-time.Hour))
	if n := sweepRevokedTokens(); n != 1 {
		t.Fatalf("首次清扫应移除 1 条，实际 %d", n)
	}
	if n := sweepRevokedTokens(); n != 0 {
		t.Errorf("二次清扫不应再移除条目，实际移除 %d", n)
	}
}

func TestGetUserIDFromContextRejectsNegative(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name  string
		value any
	}{
		{"float64 负数", float64(-1)},
		{"float64 极小负数", float64(-0.5)},
		{"int 负数", int(-1)},
		{"int32 负数（不匹配任何分支）", int32(-1)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(nil)
			c.Set("user_id", tc.value)
			got, ok := GetUserIDFromContext(c)
			if ok {
				t.Errorf("负数 user_id 必须被拒绝，却返回 (%d, true) —— uint 环绕后该值远大于 0，"+
					"会绕过「userID>0 才过滤」的判断", got)
			}
			if got != 0 {
				t.Errorf("拒绝时必须返回 0，实际 %d", got)
			}
		})
	}
}

func TestGetUserIDFromContextAcceptsValidValues(t *testing.T) {
	gin.SetMode(gin.TestMode)

	c, _ := gin.CreateTestContext(nil)
	c.Set("user_id", uint(42))
	got, ok := GetUserIDFromContext(c)
	if !ok || got != 42 {
		t.Errorf("合法 uint user_id 应原样返回，实际 (%d, %v)", got, ok)
	}

	c2, _ := gin.CreateTestContext(nil)
	c2.Set("user_id", float64(7))
	got2, ok2 := GetUserIDFromContext(c2)
	if !ok2 || got2 != 7 {
		t.Errorf("合法 float64 user_id 应原样返回，实际 (%d, %v)", got2, ok2)
	}

	// 未设置时返回 (0, false)
	c3, _ := gin.CreateTestContext(nil)
	got3, ok3 := GetUserIDFromContext(c3)
	if ok3 || got3 != 0 {
		t.Errorf("未设置 user_id 时应返回 (0, false)，实际 (%d, %v)", got3, ok3)
	}
}
