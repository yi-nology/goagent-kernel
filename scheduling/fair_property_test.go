// fair_property_test.go —— 公平性偏差上界的性质测试（issue #634）。
//
// 「最欠者优先」此前没有可判的上界——「某租户饿死」只能靠人读输出。
// 本文件把上界机判化：权重 ≥1 的整数权下，任何「Pick 即 Record」的完整
// 轮转里，任一参与者的 served/weight 与最高者的差**恒 ≤ 1**（贪心最欠者
// 优先的常规界定；归纳：每轮把 argmin 抬高 1/w_i ≤ 1，差值不会被放大）。
//
// 判据本体是纯函数（返回违规描述，不 t.Fatal）：坏选择器（持续饿死某档）
// 必须被打红——「开着绿」的用例不算钉住， teeth 由饿死变异提供。
package scheduling

import (
	"fmt"
	"testing"
)

// shareDeviationViolation 公平上界的判定口径（判据只有一份）：
// max(served/w) − min(served/w) ≤ 1，否则点名最高者与最低者。
// 参与者集合以**权重表**为准（账目里缺席 = 0 份——只遍历账目会让「从未
// 被服务」的参与者隐身，饿死变异正是靠这个洞漏判的）。返回违规描述
// （空串 = 通过）。
func shareDeviationViolation(served map[string]uint64, weights map[string]int) string {
	if len(weights) == 0 {
		return "权重表为空——判定失去前提"
	}
	bestRatio, worstRatio := -1.0, -1.0
	var bestKey, worstKey string
	for key, w := range weights {
		if w <= 0 {
			return fmt.Sprintf("参与者 %s 权重 %d ≤ 0——权重表不合法", key, w)
		}
		ratio := float64(served[key]) / float64(w)
		if bestRatio < 0 || ratio > bestRatio {
			bestRatio, bestKey = ratio, key
		}
		if worstRatio < 0 || ratio < worstRatio {
			worstRatio, worstKey = ratio, key
		}
	}
	if bestRatio-worstRatio > 1 {
		return fmt.Sprintf("公平偏差超上界：%s 每权重份已得 %.3f，%s 仅 %.3f（差 %.3f > 1）——后者被饿死",
			bestKey, bestRatio, worstKey, worstRatio, bestRatio-worstRatio)
	}
	return ""
}

// runFairRotation 跑 rounds 轮「Pick 即 Record」，返回 served 快照。
func runFairRotation(p *FairPicker, rounds int) map[string]uint64 {
	for range rounds {
		p.Record(p.Pick())
	}
	return p.Served()
}

// TestFairPickerShareDeviationBounded 混合权重下偏差上界恒成立，
// 且权重变更重建（携带 served）后公平性延续、序列确定。
func TestFairPickerShareDeviationBounded(t *testing.T) {
	weights := map[string]int{"alpha": 1, "beta": 2, "gamma": 5, "delta": 1}
	p, err := NewFairPicker(weights)
	if err != nil {
		t.Fatal(err)
	}
	served := runFairRotation(p, 500)
	if v := shareDeviationViolation(served, weights); v != "" {
		t.Fatalf("500 轮后 %s", v)
	}

	// 权重变更重建：携带 served，不重置账目——公平从原处继续。
	carried := p.Served()
	p2, err := NewFairPickerWithServed(weights, carried)
	if err != nil {
		t.Fatalf("带 served 重建失败: %v", err)
	}
	if got := p2.Served(); len(got) != len(carried) {
		t.Fatalf("重建后 served 快照不得丢失（%d → %d）", len(carried), len(got))
	}
	// 重建是确定性的：同权重同账目，序列从同一处继续。
	q, _ := NewFairPickerWithServed(weights, carried)
	for range 50 {
		a, b := p2.Pick(), q.Pick()
		if a != b {
			t.Fatalf("重建后选择不再确定：%s ≠ %s（同权重同账目）", a, b)
		}
		p2.Record(a)
		q.Record(b)
	}
	if v := shareDeviationViolation(p2.Served(), weights); v != "" {
		t.Fatalf("重建后 %s", v)
	}

	// 零轮次边界：初始全 0 账目也必须通过（差 0 ≤ 1）。
	fresh, _ := NewFairPicker(weights)
	if v := shareDeviationViolation(fresh.Served(), weights); v != "" {
		t.Fatalf("初始账目 %s", v)
	}
}

// starvationPicker 坏选择器：永远选第一个参与者——持续饿死其余各档。
type starvationPicker struct {
	keys   []string
	served map[string]uint64
}

func newStarvationPicker(keys []string) *starvationPicker {
	return &starvationPicker{keys: keys, served: map[string]uint64{}}
}

func (s *starvationPicker) Pick() string { return s.keys[0] }

func (s *starvationPicker) Record(key string) { s.served[key]++ }

// TestFairShareJudgmentCatchesStarvation 套件牙齿：饿死变异必须被打红。
// 「开着绿」不算钉住——判据对最该拦的坏实现一声不吭就等于没有。
func TestFairShareJudgmentCatchesStarvation(t *testing.T) {
	keys := []string{"alpha", "beta"}
	bad := newStarvationPicker(keys)
	for range 100 {
		bad.Record(bad.Pick())
	}
	v := shareDeviationViolation(bad.served, map[string]int{"alpha": 1, "beta": 1})
	if v == "" {
		t.Fatal("饿死变异（alpha 独占 100 轮、beta 零服务）未被判定打红——判据没有牙齿")
	}
	t.Logf("饿死变异命中判据：%s", v)
}
