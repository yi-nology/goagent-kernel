package checkpoint

// issue #724 的两条回归用例。机制单源到 pkg/seqgate 后（PR #729 / v0.99.1），
// 这两条正是当时留在盲区的形态：
//
//	① 回滚不得清掉 Seed 建立的**已落库地板**——清掉就是恢复点静默回退；
//	② 已落库的序号必须能从**在途集**摘除——摘不掉就是长 run 下无界增长。
//
// 合成夹具，不带领域味。

import (
	"testing"

	"github.com/oekit/pkg/errors"
)

// TestSeedFloorSurvivesRelease ①：重启回灌后的第一次落库抖动不得把基线清掉。
//
// 旧实现把「已落库地板」与「在途集」同构在一张表上，Release 在在途集归空时
// 连 Seed 建立的持久化地板一起删掉 ⇒ 地板从 5 跌到「无」⇒ seq=3 的陈旧慢写
// 畅通无阻（恢复点静默回退，正是本闸要防的那件事）。
func TestSeedFloorSurvivesRelease(t *testing.T) {
	g := NewSeqGate()
	g.Seed("r", 5)

	if err := g.Accept(snap("r", 6, "running")); err != nil {
		t.Fatalf("Seed 之后更高序号应放行: %v", err)
	}
	// 模拟 Store.Save 失败 → 回滚
	if !g.Release("r", 6) {
		t.Fatal("在途序号应可回滚")
	}
	if got := g.Last("r"); got != 5 {
		t.Fatalf("回滚后地板必须回落到已落库基线 5，实得 %d", got)
	}
	// 陈旧慢写仍必须被拒——这才是「恢复点不回退」的实质判据
	if err := g.Accept(snap("r", 3, "running")); !errors.Is(err, ErrStaleSeq) {
		t.Fatalf("陈旧慢写必须被拒（期望 ErrStaleSeq），实得 %v", err)
	}
}

// TestCommitRemovesFromInflight ②：已落库的序号必须从在途集摘除。
//
// 不调 Commit ⇒ 每次 Accept 的序号都留在在途集里 ⇒ 长 run 下确定性内存增长。
func TestCommitRemovesFromInflight(t *testing.T) {
	g := NewSeqGate()
	const n = 32
	for i := uint64(1); i <= n; i++ {
		if err := g.Accept(snap("r", i, "running")); err != nil {
			t.Fatalf("第 %d 个序号应放行: %v", i, err)
		}
		if !g.Commit("r", i) {
			t.Fatalf("第 %d 个序号已落库，应被 Commit 认领", i)
		}
	}
	if got := g.g.Pending("r"); got != 0 {
		t.Fatalf("全部已落库后在途集应为空，实得 %d", got)
	}
	// 已落库地板只升不降：回滚一个早已摘除的序号是 no-op，地板不动。
	if g.Release("r", n) {
		t.Fatal("已 Commit 的序号不再在途，Release 应为 no-op")
	}
	if got := g.Last("r"); got != n {
		t.Fatalf("地板应为已落库序号 %d，实得 %d", n, got)
	}
}

// TestCommitAfterReleaseIsNoop Commit 与 Release 互斥：先回滚再 Commit 是 no-op，
// 不得把已落库地板抬起来（那个序号根本没落库）。
func TestCommitAfterReleaseIsNoop(t *testing.T) {
	g := NewSeqGate()
	g.Seed("r", 5)
	if err := g.Accept(snap("r", 6, "running")); err != nil {
		t.Fatal(err)
	}
	if !g.Release("r", 6) {
		t.Fatal("在途序号应可回滚")
	}
	if g.Commit("r", 6) {
		t.Fatal("已回滚的序号不再在途，Commit 应为 no-op")
	}
	if got := g.Last("r"); got != 5 {
		t.Fatalf("地板必须留在已落库基线 5，实得 %d", got)
	}
}
