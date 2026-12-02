package checkpoint

// 显式重开/重跑（issue #561）的负形与组合语义钉住：
//   - 未声明重开的终态异常照旧（AnomalyCompleteWithPending，旧 API 逐字不变）；
//   - 伪造/无效路径仍被拒：零值 opts 等价旧 API、图外声明不豁免终态闸、
//     词表外状态不被声明豁免；
//   - 换图收缩（done_not_in_graph）× 显式重开的组合语义互不吞并；
//   - 失序异常仍按快照自身口径，重开不吞并也不新增。
// 正形（Run 序 / Reopened 显形）见 resume_reopen_test.go。

import (
	"reflect"
	"testing"

	"github.com/yi-nology/goagent-kernel/contract"
)

// TestZeroOptionsEqualsBuildPlan 零值 opts 与旧 API 逐字等价（旧调用零感知）：
// 各形态快照（正常前缀/空洞/终态/词表外/全完成）下两入口结果逐字段一致。
func TestZeroOptionsEqualsBuildPlan(t *testing.T) {
	g := graph("step-alpha", "step-beta", "step-gamma")
	cases := []Snapshot{
		snap("run", 2, contract.StatusRunning, "step-alpha"),
		snap("run", 3, contract.StatusRunning, "step-gamma"),   // 空洞：整体重跑
		snap("run", 9, contract.StatusCancelled, "step-alpha"), // 终态 × 待执行：阻断
		snap("run", 7, "aborted", "step-alpha"),                // 词表外：阻断
		snap("run", 12, contract.StatusSucceeded, "step-alpha", "step-beta", "step-gamma"),
	}
	for i, s := range cases {
		want := BuildPlan(g, &s)
		got := BuildPlanWithOptions(g, &s, BuildPlanOptions{})
		if !reflect.DeepEqual(want, got) {
			t.Fatalf("第 %d 组：零值 opts 应与 BuildPlan 逐字一致:\nwant %+v\ngot  %+v", i, want, got)
		}
	}
}

// TestUnopenedTerminalStillBlocked 未声明重开的终态异常照旧（issue #561 前的
// 行为逐字保留）：不表态就是不重开——计划作废、无半截 Run/Skip/Reopened。
func TestUnopenedTerminalStillBlocked(t *testing.T) {
	s := snap("run", 9, contract.StatusCancelled, "step-alpha")
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta"), &s, BuildPlanOptions{})
	if !p.Blocked() || !p.HasAnomaly(AnomalyCompleteWithPending) {
		t.Fatalf("未声明重开的终态异常应照旧阻断: %+v", p.Anomalies)
	}
	if len(p.Run) != 0 || len(p.Skip) != 0 || len(p.Reopened) != 0 {
		t.Fatalf("被阻断的计划不应给出半截字段: Run=%v Skip=%v Reopened=%v", p.Run, p.Skip, p.Reopened)
	}
}

// TestForgedDeclarationNotUnlockTerminal 伪造/无效声明不能解锁终态闸：
// 只声明图外 ID 不构成有效决定——终态闸照旧阻断，图外声明被点名。
// 「绕过新 API 的伪造路径」在此收口：声明要么落在图内（生效），
// 要么被点名且不生效，没有第三种「声明了却悄悄放行」。
func TestForgedDeclarationNotUnlockTerminal(t *testing.T) {
	s := snap("run", 9, contract.StatusCancelled, "step-alpha")
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta"), &s,
		BuildPlanOptions{Reopen: []string{"step-ghost"}})
	if !p.Blocked() || !p.HasAnomaly(AnomalyCompleteWithPending) {
		t.Fatalf("图外声明不构成有效决定，终态闸应照旧阻断: %+v", p.Anomalies)
	}
	if !p.HasAnomaly(AnomalyDeclarationNotInGraph) {
		t.Fatalf("图外声明应被点名报告，实得 %+v", p.Anomalies)
	}
	found := false
	for _, a := range p.Anomalies {
		if a.Kind == AnomalyDeclarationNotInGraph && a.Step == "step-ghost" {
			found = true
		}
	}
	if !found {
		t.Fatalf("应点名声明里图外的步骤 ID，实得 %+v", p.Anomalies)
	}
	if len(p.Run) != 0 || len(p.Skip) != 0 || len(p.Reopened) != 0 {
		t.Fatalf("被阻断的计划不应给出半截字段: Run=%v Skip=%v Reopened=%v", p.Run, p.Skip, p.Reopened)
	}
}

// TestUnknownStatusNotExemptedByDeclaration 词表外状态不被声明豁免（issue #219
// 同一条口径）：「判不了」不是放行的理由——宿主若确认该状态是终态，
// 应先把快照 Status 修正为真实终态值再重判。
func TestUnknownStatusNotExemptedByDeclaration(t *testing.T) {
	s := snap("run", 7, "aborted", "step-alpha")
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta"), &s,
		BuildPlanOptions{Reopen: []string{"step-alpha"}})
	if !p.Blocked() || !p.HasAnomaly(AnomalyUnknownStatus) {
		t.Fatalf("词表外状态不得被声明豁免: %+v", p.Anomalies)
	}
	if len(p.Run) != 0 || len(p.Skip) != 0 || len(p.Reopened) != 0 {
		t.Fatalf("被阻断的计划不应给出半截字段: Run=%v Skip=%v Reopened=%v", p.Run, p.Skip, p.Reopened)
	}
}

// TestDoneNotInGraphWithReopen 换图收缩 × 显式重开组合：两个面互不吞并——
// 图外完成项照旧点名，重开照常生效（终态闸按声明豁免）。
func TestDoneNotInGraphWithReopen(t *testing.T) {
	s := snap("run", 4, contract.StatusCancelled, "step-alpha", "step-removed")
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta"), &s,
		BuildPlanOptions{Reopen: []string{"step-alpha"}})
	if p.Blocked() {
		t.Fatalf("显式重开应豁免终态闸: %+v", p.Anomalies)
	}
	if !p.HasAnomaly(AnomalyDoneNotInGraph) {
		t.Fatalf("图外完成项应照旧点名，实得 %+v", p.Anomalies)
	}
	if !reflect.DeepEqual(p.Run, []string{"step-alpha", "step-beta"}) {
		t.Fatalf("重开应照常生效（含级联后继），实得 %v", p.Run)
	}
	if !reflect.DeepEqual(p.Reopened, []string{"step-alpha"}) {
		t.Fatalf("Reopened 应只含图内被改判步骤，实得 %v", p.Reopened)
	}
}

// TestReopenDeclarationTargetingRemovedStep 对图外的完成项声明重开：
// 声明被点名、不生效（内核不跑图外步骤，无从重开）；缩图报告照旧——
// 两份报告并存，互不顶替。
func TestReopenDeclarationTargetingRemovedStep(t *testing.T) {
	s := snap("run", 4, contract.StatusRunning, "step-alpha", "step-removed")
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta"), &s,
		BuildPlanOptions{Reopen: []string{"step-removed"}})
	if p.Blocked() {
		t.Fatalf("该异常不阻断: %+v", p.Anomalies)
	}
	if !p.HasAnomaly(AnomalyDoneNotInGraph) || !p.HasAnomaly(AnomalyDeclarationNotInGraph) {
		t.Fatalf("缩图报告与无效声明报告应并存，实得 %+v", p.Anomalies)
	}
	if !reflect.DeepEqual(p.Run, []string{"step-beta"}) {
		t.Fatalf("无效声明不改变计划：应只续跑图内未完成项，实得 %v", p.Run)
	}
	if !reflect.DeepEqual(p.Skip, []string{"step-alpha"}) {
		t.Fatalf("可信完成项照旧跳过，实得 %v", p.Skip)
	}
	if len(p.Reopened) != 0 {
		t.Fatalf("声明未生效，不应有 Reopened: %v", p.Reopened)
	}
}

// TestDeclarationNotInGraphReported 图外/空串声明逐条点名且不阻断：
// 计划照常给出（该异常只显形，不改判）。
func TestDeclarationNotInGraphReported(t *testing.T) {
	s := snap("run", 2, contract.StatusRunning, "step-alpha")
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta"), &s,
		BuildPlanOptions{Reopen: []string{"step-ghost"}, ForceRun: []string{""}})
	if p.Blocked() {
		t.Fatalf("无效声明不应阻断: %+v", p.Anomalies)
	}
	n := 0
	for _, a := range p.Anomalies {
		if a.Kind != AnomalyDeclarationNotInGraph {
			continue
		}
		n++
		if a.Step != "step-ghost" && a.Step != "" {
			t.Fatalf("点名的应是声明里的原始 ID，实得 %+v", a)
		}
	}
	if n != 2 {
		t.Fatalf("两条无效声明应各报一条（图外 + 空串），实得 %d 条: %+v", n, p.Anomalies)
	}
	if !reflect.DeepEqual(p.Run, []string{"step-beta"}) || !reflect.DeepEqual(p.Skip, []string{"step-alpha"}) {
		t.Fatalf("无效声明不改判计划: Run=%v Skip=%v", p.Run, p.Skip)
	}
}

// TestReopenKeepsPreexistingOutOfOrder 快照本身失序时，失序异常照旧报告——
// 重开不吞并它；同时由重开级联改判的步骤**不新增**异常（Reopened 已点名）。
// 已经不可信的步骤无可「重开」，Reopened 保持空。
func TestReopenKeepsPreexistingOutOfOrder(t *testing.T) {
	// 空洞快照：beta/gamma 记了完成但前缀断裂，本就不可信。
	s := snap("run", 3, contract.StatusCancelled, "step-beta", "step-gamma")
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta", "step-gamma"), &s,
		BuildPlanOptions{Reopen: []string{"step-gamma"}})
	if p.Blocked() {
		t.Fatalf("有效声明应豁免终态闸: %+v", p.Anomalies)
	}
	if !p.HasAnomaly(AnomalyDoneOutOfOrder) {
		t.Fatalf("快照本身的失序应照旧报告，实得 %+v", p.Anomalies)
	}
	if len(p.Anomalies) != 1 {
		t.Fatalf("重开级联不应新增异常（Reopened 已点名），实得 %+v", p.Anomalies)
	}
	if !reflect.DeepEqual(p.Run, []string{"step-alpha", "step-beta", "step-gamma"}) {
		t.Fatalf("失序步骤与级联都应在待执行集合里，实得 %v", p.Run)
	}
	if len(p.Reopened) != 0 {
		t.Fatalf("本就不可信的完成记录无可「重开」，实得 %v", p.Reopened)
	}
}

// TestDeclarationValidationOnFirstRun 首次执行（无快照）也校验声明：
// 图外 ID 照旧点名，图内声明是 no-op（本来就全量跑）。
func TestDeclarationValidationOnFirstRun(t *testing.T) {
	p := BuildPlanWithOptions(graph("step-alpha", "step-beta"), nil,
		BuildPlanOptions{Reopen: []string{"step-ghost"}})
	if !reflect.DeepEqual(p.Run, []string{"step-alpha", "step-beta"}) {
		t.Fatalf("首次执行应全量跑，实得 %v", p.Run)
	}
	if !p.HasAnomaly(AnomalyDeclarationNotInGraph) {
		t.Fatalf("图外声明应照旧点名，实得 %+v", p.Anomalies)
	}
}
