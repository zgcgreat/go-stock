package data

import (
	"math"
	"testing"
)

// 038 修复 P1-2：okxScoreGateApplies 必须 fail-closed —— 仅显式 any/all 放行门槛。
// 037 原写法 `== "" || == "score"` 对任意非法串返回 false（放行），会绕过
// SignalMinScore / ReverseMinScore 两道质量门槛，实盘低分信号可被误放行下单。
func TestOkxScoreGateFailClosed(t *testing.T) {
	// 应放行（不适用分数门槛）
	for _, mode := range []string{"any", "all"} {
		if okxScoreGateApplies(mode) {
			t.Errorf("mode=%q 应放行门槛", mode)
		}
	}
	// 应适用门槛（fail-closed）：空串/score/非法/大小写变体/含空格
	for _, mode := range []string{"", "score", "ANY", "Any", " any", "any ", "garbage", "scor"} {
		if !okxScoreGateApplies(mode) {
			t.Errorf("mode=%q 必须适用分数门槛（fail-closed）", mode)
		}
	}
}

// 038 修复 P2-2：SMI 阈值必须排除 Inf，与 TS 侧 Number.isFinite 同口径。
// 极值输入下 smiZoneThresholds 若把 Inf 卷入排序，bottoms/tops 会被污染，
// Go 扫描出的第 15 路信号与图表原语漂移。
func TestSmiZoneThresholdsExcludeInf(t *testing.T) {
	n := smiZoneWindow + smiMinSamples + 5
	smi := nanSlice(n)
	for i := 0; i < n; i++ {
		smi[i] = float64(i%80) - 40 // 合法有限值铺满窗口
	}
	smi[n-3] = math.Inf(1)
	smi[n-2] = math.Inf(-1)
	smi[n-1] = math.NaN()

	bottoms, tops := smiZoneThresholds(smi)
	for i := 0; i < n; i++ {
		if math.IsInf(bottoms[i], 0) || math.IsNaN(bottoms[i]) ||
			math.IsInf(tops[i], 0) || math.IsNaN(tops[i]) {
			t.Fatalf("阈值不得含 Inf/NaN: i=%d bottom=%v top=%v", i, bottoms[i], tops[i])
		}
		if bottoms[i] > tops[i] {
			t.Fatalf("bottom 不得大于 top: i=%d bottom=%v top=%v", i, bottoms[i], tops[i])
		}
	}
}

// 038 修复 P2-2：computeSmiSignals 遇 Inf/NaN 跳过，不武装、不触发。
func TestComputeSmiSignalsSkipInf(t *testing.T) {
	n := 20
	smi := nanSlice(n)
	sig := nanSlice(n)
	for i := 0; i < n; i++ {
		smi[i] = 0
	}
	smi[5] = math.Inf(1)
	smi[10] = -45
	smi[12] = -20
	sig[12] = -30
	bottoms, tops := smiZoneThresholds(smi) // 样本不足 → ±40
	buys, sells := computeSmiSignals(smi, sig, bottoms, tops, 10)
	if len(buys) != 1 || buys[0] != 12 {
		t.Fatalf("Inf 应被跳过且不污染武装，期望买点@12, got %v", buys)
	}
	if len(sells) != 0 {
		t.Fatalf("无顶部武装不应有卖点, got %v", sells)
	}
}

// 038 修复 P1-1 helper：Score 是 *float64，判重必须按值比较。
func TestPtrFloatEqForScoreChange(t *testing.T) {
	a, b := 3.0, 3.0
	if !ptrFloatEq(&a, &b) {
		t.Fatal("不同地址但同值应相等")
	}
	c := 4.0
	if ptrFloatEq(&a, &c) {
		t.Fatal("不同值应不等")
	}
	if !ptrFloatEq(nil, nil) || ptrFloatEq(&a, nil) || ptrFloatEq(nil, &a) {
		t.Fatal("nil 比较语义错误")
	}
}
