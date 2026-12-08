// fault_test.go —— fault-injection 层的 SOP 故障注入形态（K-01 / K-03 / issue #608）。
//
// 本文件以 TestFault* 命名挂进 make fault-injection（CI 独立 job）：把最贵的
// 失效面（版本错位/环依赖/自依赖的 fail-closed、局部重跑失效判定的欠失效与
// 过度失效）从全量单测里独立成层，红时信号不被几百条绿灯淹没。
package sop

import (
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/artifact"
)

// TestFaultSOPGraphAndVersionFailClosed K-01 故障注入：
//  1. 环依赖（a→b→a）与自依赖（a→a）必须在装配期 fail-closed；
//  2. 版本回退/换图/同名版本摘要篡改必须报 ErrVersionMismatch，不得在旧实例上静默继续。
func TestFaultSOPGraphAndVersionFailClosed(t *testing.T) {
	// 自依赖
	if _, err := NewVersion("def-fault", "v1", []Step{
		{ID: "a", Kind: KindScript, DependsOn: []StepID{"a"}},
	}); err == nil {
		t.Fatal("自依赖步骤必须被 NewVersion 拒绝")
	}
	// 环依赖
	if _, err := NewVersion("def-fault", "v1", []Step{
		{ID: "a", Kind: KindScript, DependsOn: []StepID{"b"}},
		{ID: "b", Kind: KindScript, DependsOn: []StepID{"a"}},
	}); err == nil {
		t.Fatal("环依赖图必须被 NewVersion 拒绝")
	}

	// 版本回退 / 换图 / 同名版本摘要篡改
	v1 := mustVersion(t, baseStep("a", KindScript), Step{ID: "b", Kind: KindScript, DependsOn: []StepID{"a"}})
	v2, err := NewVersion(v1.Definition(), "v2", []Step{
		baseStep("a", KindScript),
		Step{ID: "b", Kind: KindScript, DependsOn: []StepID{"a"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := NewRunState(v2, "run-fault")
	if err != nil {
		t.Fatal(err)
	}
	st.Status = "running"

	// 拿着旧版本 v1 去算运行在 v2 上的实例计划 ⇒ 必须 ErrVersionMismatch（禁止版本回退）
	if _, err := BuildPlan(v1, st, PlanOptions{}); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("版本回退必须报 ErrVersionMismatch，实得 %v", err)
	}
	// 同名版本内容摘要被篡改 ⇒ 必须 ErrVersionMismatch
	tampered := st.Clone()
	tampered.VersionDigest = "deadbeef"
	if _, err := BuildPlan(v2, tampered, PlanOptions{}); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("同名版本摘要漂移必须报 ErrVersionMismatch，实得 %v", err)
	}
}

// TestFaultSOPInvalidateFailClosedAndNoOverInvalidate K-03 故障注入：
//  1. 欠失效防御（fail-closed）：缺当前产物 / 缺记录 / 部分记录漏前驱 ⇒ 必须判失效进 Run 集；
//  2. 过度失效防御：上游分支 a 产物变化只应失效 a→b→d，独立并行根 c 不得被误伤。
func TestFaultSOPInvalidateFailClosedAndNoOverInvalidate(t *testing.T) {
	v := k03Version(t)
	st, current := k03State(t, v)

	// 1a. 缺记录默认 fail-closed
	noRec := st.Clone()
	delete(noRec.Records, "b")
	_, invalid, err := Invalidate(v, noRec, current, InvalidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(invalid) != 2 || invalid[0] != "b" || invalid[1] != "d" {
		t.Fatalf("缺记录必须 fail-closed 失效 b 与下游 d，实得 %v", invalid)
	}

	// 1b. 部分记录漏前驱（d 依赖 b,c 但记录里删掉 c）⇒ fail-closed
	partial := st.Clone()
	delete(partial.Records["d"].Inputs, "c")
	_, invalid, err = Invalidate(v, partial, current, InvalidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(invalid) != 1 || invalid[0] != "d" {
		t.Fatalf("部分记录漏有效前驱必须 fail-closed 失效 d，实得 %v", invalid)
	}

	// 1c. current 缺产物引用 ⇒ fail-closed
	curMissing := map[StepID]artifact.Ref{"a": current["a"], "c": current["c"], "d": current["d"]}
	_, invalid, err = Invalidate(v, st, curMissing, InvalidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(invalid) != 2 || invalid[0] != "b" || invalid[1] != "d" {
		t.Fatalf("current 缺 b 产物引用必须 fail-closed 失效 b 与下游 d，实得 %v", invalid)
	}

	// 2. 防过度失效：a 变更只失效 a/b/d，独立并行分支 c 必须保留在完成集内
	curChanged := map[StepID]artifact.Ref{
		"a": artRef("a-2", "A2"),
		"b": current["b"],
		"c": current["c"],
		"d": current["d"],
	}
	out, invalid, err := Invalidate(v, st, curChanged, InvalidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(invalid) != 3 || invalid[0] != "a" || invalid[1] != "b" || invalid[2] != "d" {
		t.Fatalf("a 变更应仅级联失效 [a b d]，实得 %v", invalid)
	}
	if !out.IsDone("c") {
		t.Fatalf("未受影响的并行分支 c 不得被过度失效（Done=%v）", out.Done)
	}
}
