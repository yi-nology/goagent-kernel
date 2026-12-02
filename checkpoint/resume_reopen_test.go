package checkpoint

// 显式重开/重跑（BuildPlanWithOptions，issue #561）的正形钉住：
// 终态 × 声明重开 → Run 序正确 + Reopened 显形（含级联）。
// 阻断/伪造/组合语义的负形钉住见 resume_reopen_gate_test.go。

import (
	"reflect"
	"testing"

	"github.com/yi-nology/goagent-kernel/contract"
)

// fanOut 声明过依赖的合成图：prep → plug-a / plug-b（并行组）→ finalize（汇聚）。
func fanOut() []StepDef {
	return []StepDef{
		{ID: "step-prep"},
		{ID: "step-plug-a", DependsOn: []string{"step-prep"}},
		{ID: "step-plug-b", DependsOn: []string{"step-prep"}},
		{ID: "step-finalize", DependsOn: []string{"step-plug-a", "step-plug-b"}},
	}
}

// TestReopenChainResetsTrustedSteps 链式图上重开中段：被重开步骤与级联后继
// 改判待执行，其余照旧跳过；Reopened 显形（含级联）；快照本身说得清来历，
// 不新增失序异常；终态闸按声明豁免。
func TestReopenChainResetsTrustedSteps(t *testing.T) {
	s := snap("run", 3, contract.StatusCancelled,
		"step-alpha", "step-beta", "step-gamma")
	p := BuildPlanWithOptions(
		graph("step-alpha", "step-beta", "step-gamma", "step-delta", "step-epsilon"), &s,
		BuildPlanOptions{Reopen: []string{"step-beta"}})
	if p.Blocked() {
		t.Fatalf("显式重开应豁免终态闸: %+v", p.Anomalies)
	}
	if !reflect.DeepEqual(p.Skip, []string{"step-alpha"}) {
		t.Fatalf("未被重开且可信的前缀应照旧跳过，实得 %v", p.Skip)
	}
	if !reflect.DeepEqual(p.Run, []string{"step-beta", "step-gamma", "step-delta", "step-epsilon"}) {
		t.Fatalf("被重开步骤及其级联后继应按图序重跑，实得 %v", p.Run)
	}
	if !reflect.DeepEqual(p.Reopened, []string{"step-beta", "step-gamma"}) {
		t.Fatalf("Reopened 应含被声明步骤与级联后继（被改判者），实得 %v", p.Reopened)
	}
	if len(p.Anomalies) != 0 {
		t.Fatalf("快照自身说得清来历时不应报异常: %+v", p.Anomalies)
	}
}

// TestReopenDeclaredDepsCascades 声明过依赖的图上重开：级联沿依赖闭包走——
// 汇聚步被带起，与被重开步骤无依赖关系的并行兄弟照旧跳过；Run 按依赖拓扑序。
func TestReopenDeclaredDepsCascades(t *testing.T) {
	s := snap("run", 4, contract.StatusCancelled,
		"step-prep", "step-plug-a", "step-plug-b")
	p := BuildPlanWithOptions(fanOut(), &s, BuildPlanOptions{Reopen: []string{"step-plug-a"}})
	if p.Blocked() {
		t.Fatalf("显式重开应豁免终态闸: %+v", p.Anomalies)
	}
	if !reflect.DeepEqual(p.Skip, []string{"step-prep", "step-plug-b"}) {
		t.Fatalf("与被重开步骤无依赖关系的步骤应照旧跳过，实得 %v", p.Skip)
	}
	if !reflect.DeepEqual(p.Run, []string{"step-plug-a", "step-finalize"}) {
		t.Fatalf("级联裁剪应沿依赖闭包给出（汇聚步被带起），实得 %v", p.Run)
	}
	// Reopened 只含被改判者：finalize 本就待执行（无可丢弃的完成记录），
	// 不算「重开」——它显形在 Run 里。
	if !reflect.DeepEqual(p.Reopened, []string{"step-plug-a"}) {
		t.Fatalf("Reopened 应只显形被改判步骤（本就待执行的不算），实得 %v", p.Reopened)
	}
	if len(p.Anomalies) != 0 {
		t.Fatalf("并行组的合法完成集不被重开破坏时不应报异常: %+v", p.Anomalies)
	}
}

// TestReopenPrepCascadesAll 重开并行组的前置：级联带走整组，Run 为完整拓扑序，
// Skip 清空。
func TestReopenPrepCascadesAll(t *testing.T) {
	s := snap("run", 4, contract.StatusCancelled,
		"step-prep", "step-plug-a", "step-plug-b")
	p := BuildPlanWithOptions(fanOut(), &s, BuildPlanOptions{Reopen: []string{"step-prep"}})
	if p.Blocked() {
		t.Fatalf("显式重开应豁免终态闸: %+v", p.Anomalies)
	}
	all := []string{"step-prep", "step-plug-a", "step-plug-b", "step-finalize"}
	if !reflect.DeepEqual(p.Run, all) {
		t.Fatalf("重开前置应级联带走整组（拓扑序），实得 %v", p.Run)
	}
	// Reopened 只含被改判者（原可信完成的三个）；finalize 本就待执行，不算。
	if !reflect.DeepEqual(p.Reopened, []string{"step-prep", "step-plug-a", "step-plug-b"}) {
		t.Fatalf("Reopened 应显形全部被改判步骤，实得 %v", p.Reopened)
	}
	if len(p.Skip) != 0 {
		t.Fatalf("整组被级联重开后不应残留 Skip，实得 %v", p.Skip)
	}
}

// TestForceRunRerunsWithoutCascade 显式重跑：目标重跑、完成记录仍可信、
// 后继不级联——与 Reopen 的分界。
func TestForceRunRerunsWithoutCascade(t *testing.T) {
	s := snap("run", 3, contract.StatusCancelled,
		"step-alpha", "step-beta", "step-gamma")
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta", "step-gamma"), &s,
		BuildPlanOptions{ForceRun: []string{"step-alpha"}})
	if p.Blocked() {
		t.Fatalf("显式重跑应豁免终态闸: %+v", p.Anomalies)
	}
	if !reflect.DeepEqual(p.Run, []string{"step-alpha"}) {
		t.Fatalf("只应重跑被声明的步骤，实得 %v", p.Run)
	}
	if !reflect.DeepEqual(p.Skip, []string{"step-beta", "step-gamma"}) {
		t.Fatalf("ForceRun 不级联：后继完成记录仍可信、照旧跳过，实得 %v", p.Skip)
	}
	if len(p.Reopened) != 0 {
		t.Fatalf("ForceRun 不丢弃完成记录，不应进 Reopened: %v", p.Reopened)
	}
	if len(p.Anomalies) != 0 {
		t.Fatalf("不应报异常: %+v", p.Anomalies)
	}
}

// TestForceRunOnFullyDoneTerminal 全部完成 + 终态 + 只重跑一个环节：
// 「终态运行上换参数重跑指定环节」的正形——不阻断，其余照旧跳过。
func TestForceRunOnFullyDoneTerminal(t *testing.T) {
	s := snap("run", 12, contract.StatusSucceeded,
		"step-alpha", "step-beta", "step-gamma")
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta", "step-gamma"), &s,
		BuildPlanOptions{ForceRun: []string{"step-beta"}})
	if p.Blocked() {
		t.Fatalf("终态运行上显式重跑指定环节不应阻断: %+v", p.Anomalies)
	}
	if !reflect.DeepEqual(p.Run, []string{"step-beta"}) {
		t.Fatalf("只应重跑指定环节，实得 %v", p.Run)
	}
	if !reflect.DeepEqual(p.Skip, []string{"step-alpha", "step-gamma"}) {
		t.Fatalf("其余环节照旧跳过，实得 %v", p.Skip)
	}
	if len(p.Reopened) != 0 || len(p.Anomalies) != 0 {
		t.Fatalf("干净重跑不应有 Reopened/异常: %v %+v", p.Reopened, p.Anomalies)
	}
}

// TestReopenPendingStepIsNoopButValidDecision 对本就待执行的步骤声明重开：
// 改判是 no-op（它本来就在 Run 里，无可丢弃的完成记录），
// 但声明仍构成有效决定——终态闸按它豁免。
func TestReopenPendingStepIsNoopButValidDecision(t *testing.T) {
	s := snap("run", 9, contract.StatusCancelled, "step-alpha")
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta"), &s,
		BuildPlanOptions{Reopen: []string{"step-beta"}})
	if p.Blocked() {
		t.Fatalf("对图内待执行步骤的声明是有效决定，应豁免终态闸: %+v", p.Anomalies)
	}
	if !reflect.DeepEqual(p.Run, []string{"step-beta"}) {
		t.Fatalf("待执行步骤照常在 Run，实得 %v", p.Run)
	}
	if !reflect.DeepEqual(p.Skip, []string{"step-alpha"}) {
		t.Fatalf("可信完成项照旧跳过，实得 %v", p.Skip)
	}
	if len(p.Reopened) != 0 {
		t.Fatalf("无可丢弃的完成记录，不应有 Reopened: %v", p.Reopened)
	}
}

// TestReopenPlanDeterministic 同一输入必得同一重开计划（含 Reordered 的
// Reopened 序）——重开不引入任何迭代序敏感面。
func TestReopenPlanDeterministic(t *testing.T) {
	g := fanOut()
	s := snap("run", 4, contract.StatusCancelled, "step-prep", "step-plug-a", "step-plug-b")
	first := BuildPlanWithOptions(g, &s, BuildPlanOptions{Reopen: []string{"step-plug-a"}})
	for i := 0; i < 20; i++ {
		got := BuildPlanWithOptions(g, &s, BuildPlanOptions{Reopen: []string{"step-plug-a"}})
		if !reflect.DeepEqual(got, first) {
			t.Fatalf("第 %d 次结果不一致:\n%+v\n%+v", i, first, got)
		}
	}
}

// TestReopenNoAlias 结果切片不得与快照 Done 共享底层数组，Reopened 与
// Run/Skip 也各自独立（issue #393 同一面在重开路径上的回声）。
func TestReopenNoAlias(t *testing.T) {
	s := snap("run", 3, contract.StatusCancelled,
		"step-alpha", "step-beta", "step-gamma")
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta", "step-gamma"), &s,
		BuildPlanOptions{Reopen: []string{"step-alpha"}})
	if len(p.Reopened) == 0 || len(p.Run) == 0 {
		t.Fatalf("前置条件不成立: Reopened=%v Run=%v", p.Reopened, p.Run)
	}
	doneBefore := append([]string(nil), s.Done...)
	reopenedBefore := append([]string(nil), p.Reopened...)
	p.Run[0] = "mutated"
	if !reflect.DeepEqual(s.Done, doneBefore) {
		t.Fatalf("Run 与快照 Done 共享了底层数组: %v", s.Done)
	}
	if !reflect.DeepEqual(p.Reopened, reopenedBefore) {
		t.Fatalf("Run 与 Reopened 共享了底层数组: %v", p.Reopened)
	}
}

// TestReconcileClonesReopened Reconcile 的出口隔离覆盖 Reopened（issue #380
// 同一面）：返回值不得与入参 Plan 的 Reopened 共享底层数组。
func TestReconcileClonesReopened(t *testing.T) {
	s := snap("run", 9, contract.StatusCancelled, "step-alpha", "step-beta")
	in := BuildPlanWithOptions(graph("step-alpha", "step-beta", "step-gamma"), &s,
		BuildPlanOptions{Reopen: []string{"step-alpha"}})
	if len(in.Reopened) == 0 {
		t.Fatalf("前置条件不成立: Reopened=%v", in.Reopened)
	}
	before := append([]string(nil), in.Reopened...)
	out := Reconcile(in, nil)
	out.Reopened[0] = "mutated"
	if !reflect.DeepEqual(in.Reopened, before) {
		t.Fatalf("Reconcile 的返回值与入参 Reopened 共享了底层数组: %v", in.Reopened)
	}
}
