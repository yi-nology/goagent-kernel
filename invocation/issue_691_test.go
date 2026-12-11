package invocation

import (
	"testing"

	"github.com/oekit/pkg/errors"
)

// #691：词表外取值与非法转移必须**可分辨**——对齐 statemachine 的
// ErrUnknownStatus 与 issue #325 的三态分类纪律（statemachine / controlplane /
// checkpoint 同批已拆开，invocation 是最后一个漏项）。
//
// 旧实现把两者压成同一条 ErrIllegalTransition ⇒ 宿主照错误方向去查 Advance
// 代码而非数据来源，正是 #325 注释点名要消灭的误诊路径。
//
// 判据两路：
// ① 两个哨兵互不相认——errors.Is 能分开判「读不懂的状态」与「推进顺序错」；
// ② Recovery 对词表外状态给 ActionReconcile（unknown 在恢复面的投影），
//
//	且词表内状态不得被误判成同一个结论（否则该判据无区分力）。
func TestUnknownStateDistinguishableFromIllegalTransition(t *testing.T) {
	if errors.Is(ErrUnknownState, ErrIllegalTransition) {
		t.Fatal("ErrUnknownState 不得被判成 ErrIllegalTransition（词表外取值 ≠ 迁移写错）")
	}
	if errors.Is(ErrIllegalTransition, ErrUnknownState) {
		t.Fatal("ErrIllegalTransition 不得被判成 ErrUnknownState（迁移写错 ≠ 词表外取值）")
	}
	if !errors.Is(ErrUnknownState, ErrUnknownState) {
		t.Fatal("ErrUnknownState 自身必须可判")
	}
}

func TestRecoveryUnknownStateIsReconcileProjection(t *testing.T) {
	if got := Recovery(Entry{State: State("not-in-vocabulary")}); got != ActionReconcile {
		t.Fatalf("词表外状态的恢复处置应是 ActionReconcile（unknown 的投影）: %v", got)
	}
	// 正对照：词表内状态不得落到同一个结论——否则上面那条是恒真断言。
	if got := Recovery(Entry{State: StatePlanned}); got != ActionExecute {
		t.Fatalf("planned 的恢复处置应是 ActionExecute: %v", got)
	}
}
