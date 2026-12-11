package sop

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/contract"
)

func forkJoinVersion(t *testing.T) (*Version, RunState) {
	t.Helper()
	v := mustVersion(t,
		baseStep("a", KindScript),
		Step{ID: "b", Kind: KindScript, DependsOn: []StepID{"a"}},
		Step{ID: "c", Kind: KindScript, DependsOn: []StepID{"a"}},
		Step{ID: "d", Kind: KindScript, DependsOn: []StepID{"b", "c"}},
	)
	st, err := NewRunState(v, "run-1")
	if err != nil {
		t.Fatal(err)
	}
	st.Status = contract.StatusRunning
	st.Done = []StepID{"a"}
	return v, st
}

func TestBuildPlanGolden(t *testing.T) {
	v, st := forkJoinVersion(t)
	p, err := BuildPlan(v, st, PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(
		`{"version":{"definition":"def","version":"v1","digest":%q},`+
			`"run":["b","c","d"],"skip":["a"],"reopened":[],`+
			`"waves":[["b","c"],["d"]],"blocked":false,"anomalies":[]}`,
		v.Digest())
	if string(raw) != want {
		t.Fatalf("计划不是逐字确定:\n got %s\nwant %s", raw, want)
	}
	// 同一版本 + 同一状态，重复计算逐字相同。
	for i := 0; i < 3; i++ {
		again, err := BuildPlan(v, st.Clone(), PlanOptions{})
		if err != nil {
			t.Fatal(err)
		}
		rawAgain, _ := json.Marshal(again)
		if string(rawAgain) != want {
			t.Fatalf("第 %d 次计划漂移: %s", i+2, rawAgain)
		}
	}
	// 用不同书写顺序构造的同一版本，计划同样逐字相同。
	v2, err := NewVersion("def", "v1", []Step{
		Step{ID: "d", Kind: KindScript, DependsOn: []StepID{"c", "b"}},
		Step{ID: "c", Kind: KindScript, DependsOn: []StepID{"a"}},
		Step{ID: "b", Kind: KindScript, DependsOn: []StepID{"a"}},
		baseStep("a", KindScript),
	})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := BuildPlan(v2, st.Clone(), PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	raw2, _ := json.Marshal(p2)
	if string(raw2) != want {
		t.Fatalf("不同书写顺序的计划漂移: %s", raw2)
	}
}

func TestBuildPlanVersionMismatch(t *testing.T) {
	v, st := forkJoinVersion(t)
	v2, err := NewVersion("def", "v2", v.Steps())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BuildPlan(v2, st, PlanOptions{}); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("换版本应被拒: %v", err)
	}
	// 同名版本但内容变了（摘要不同）同样拒绝。
	v3, err := NewVersion("def", "v1", []Step{{ID: "a", Kind: KindAgent}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BuildPlan(v3, st, PlanOptions{}); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("同名版本内容变化应被拒: %v", err)
	}
	if _, err := BuildPlan(nil, st, PlanOptions{}); err == nil {
		t.Fatalf("nil 版本应报错")
	}
}

func TestBuildPlanReopenAndForceRun(t *testing.T) {
	v, st := forkJoinVersion(t)
	// Done 只有 a：默认 b/c/d 全要跑。
	// Reopen a：级联到全部（a 本身在快照里已完成）。
	st2 := st.Clone()
	st2.Done = []StepID{"a", "b", "c"}
	p, err := BuildPlan(v, st2, PlanOptions{Reopen: []StepID{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Run, []StepID{"a", "b", "c", "d"}) {
		t.Fatalf("Reopen 应级联全部后继: %v", p.Run)
	}
	if !reflect.DeepEqual(p.Reopened, []StepID{"a", "b", "c"}) {
		t.Fatalf("Reopened 未显形: %v", p.Reopened)
	}
	// ForceRun a：只重跑 a，不级联（b/c 仍可信）。
	p, err = BuildPlan(v, st2, PlanOptions{ForceRun: []StepID{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Run, []StepID{"a", "d"}) {
		t.Fatalf("ForceRun 不应级联（d 本来就未完成）: %v", p.Run)
	}
	// 图外声明不生效但点名报告。
	p, err = BuildPlan(v, st2, PlanOptions{Reopen: []StepID{"missing"}})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range p.Anomalies {
		if string(a.Kind) == "declaration_not_in_graph" {
			found = true
		}
	}
	if !found {
		t.Fatalf("图外声明未报告: %+v", p.Anomalies)
	}
}

func TestBuildPlanTerminalBlocked(t *testing.T) {
	v := mustVersion(t, baseStep("a", KindScript), baseStep("b", KindScript))
	st, _ := NewRunState(v, "r")
	st.Status = contract.StatusSucceeded
	st.Done = []StepID{"a"} // b 未完成 ⇒ 终态 + 挂起
	p, err := BuildPlan(v, st, PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Blocked || len(p.Run) != 0 {
		t.Fatalf("终态+未完成应阻断: %+v", p)
	}
	// 显式 Reopen 才放行（终态闸按声明豁免）。
	p, err = BuildPlan(v, st, PlanOptions{Reopen: []StepID{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Blocked || len(p.Run) == 0 {
		t.Fatalf("显式重开后不应阻断: %+v", p)
	}
}

func TestBuildPlanEmptySlicesNotNil(t *testing.T) {
	v := mustVersion(t, baseStep("a", KindScript))
	st, _ := NewRunState(v, "r")
	st.Status = contract.StatusSucceeded
	st.Done = []StepID{"a"}
	p, err := BuildPlan(v, st, PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "null") {
		t.Fatalf("空切片被序列化成 null: %s", raw)
	}
}

func conditionVersion(t *testing.T) *Version {
	t.Helper()
	return mustVersion(t,
		baseStep("root", KindScript),
		Step{ID: "branch_a", Kind: KindScript, DependsOn: []StepID{"root"}, When: "cond_a"},
		Step{ID: "branch_b", Kind: KindScript, DependsOn: []StepID{"root"}, When: "cond_b"},
		Step{ID: "join", Kind: KindScript, DependsOn: []StepID{"branch_a", "branch_b"}},
		Step{ID: "only_a", Kind: KindScript, DependsOn: []StepID{"branch_a"}},
	)
}

func TestApplyConditionsDeterministicSkip(t *testing.T) {
	v := conditionVersion(t)
	st, _ := NewRunState(v, "cond-run")
	st.Status = contract.StatusRunning
	st.Done = []StepID{"root"}
	base, err := BuildPlan(v, st, PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p, err := ApplyConditions(v, st, base, map[StepID]bool{
		"branch_a": false,
		"branch_b": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// branch_a 未选中；only_a 上游全跳过 ⇒ 自动跳过；join 混依赖 ⇒ 执行。
	if !reflect.DeepEqual(p.Run, []StepID{"branch_b", "join"}) {
		t.Fatalf("条件后的 Run 不对: %v", p.Run)
	}
	if !reflect.DeepEqual(p.Skip, []StepID{"branch_a", "only_a", "root"}) {
		t.Fatalf("条件后的 Skip 不对（应含已完成的 root）: %v", p.Skip)
	}
	if !reflect.DeepEqual(p.Waves, [][]StepID{{"branch_b"}, {"join"}}) {
		t.Fatalf("条件后的波次不对: %v", p.Waves)
	}
	// 输入计划未被改写。
	if !reflect.DeepEqual(base.Run, []StepID{"branch_a", "branch_b", "join", "only_a"}) {
		t.Fatalf("ApplyConditions 改写了输入计划: %v", base.Run)
	}
	// 重复调用结果一致。
	p2, err := ApplyConditions(v, st, base, map[StepID]bool{
		"branch_a": false,
		"branch_b": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(p)
	b, _ := json.Marshal(p2)
	if string(a) != string(b) {
		t.Fatalf("条件计划不确定:\n%s\n%s", a, b)
	}
}

func TestApplyConditionsUsesHistoricalSkip(t *testing.T) {
	v := conditionVersion(t)
	st, _ := NewRunState(v, "cond-restart")
	st.Status = contract.StatusRunning
	// 历史：root 正常完成，branch_a 上次条件未选中被记跳过。
	st.Done = []StepID{"root", "branch_a"}
	st.Skipped = []StepID{"branch_a"}
	base, err := BuildPlan(v, st, PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// 本次只剩 branch_b 需要判定，join 混依赖要跑，only_a 因上游历史跳过自动跳过。
	p, err := ApplyConditions(v, st, base, map[StepID]bool{"branch_b": true})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Run, []StepID{"branch_b", "join"}) {
		t.Fatalf("历史跳过没有参与自动跳过判据: %v", p.Run)
	}
	if !reflect.DeepEqual(p.Skip, []StepID{"branch_a", "only_a", "root"}) {
		t.Fatalf("跳过硬编码进 Skip 不对: %v", p.Skip)
	}
}

func TestApplyConditionsErrors(t *testing.T) {
	v := conditionVersion(t)
	st, _ := NewRunState(v, "cond-run")
	st.Status = contract.StatusRunning
	st.Done = []StepID{"root"}
	base, _ := BuildPlan(v, st, PlanOptions{})

	if _, err := ApplyConditions(v, st, base, map[StepID]bool{"branch_a": true}); !errors.Is(err, ErrConditionUnresolved) {
		t.Fatalf("缺条件判定应报 ErrConditionUnresolved: %v", err)
	}
	if _, err := ApplyConditions(v, st, base, map[StepID]bool{
		"branch_a": true, "branch_b": true, "join": true,
	}); !errors.Is(err, ErrUnexpectedCondition) {
		t.Fatalf("给无条件步骤判定应报 ErrUnexpectedCondition: %v", err)
	}
	blocked := Plan{Version: v.Ref(), Blocked: true, Run: []StepID{}, Skip: []StepID{}, Waves: [][]StepID{}}
	if _, err := ApplyConditions(v, st, blocked, nil); !errors.Is(err, ErrPlanBlocked) {
		t.Fatalf("阻断计划应报 ErrPlanBlocked: %v", err)
	}
	wrong := base
	wrong.Version.Version = "v2"
	if _, err := ApplyConditions(v, st, wrong, nil); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("计划版本不匹配应报 ErrVersionMismatch: %v", err)
	}
}

// TestApplyConditionsDecisionKeyOwnership #695：判定键的归属必须显形。
//
// 三分支：Run 内（正常）/ 版本内但不在 Run（如已跳过步骤）/ 版本外。
// 前两者此前对「Run 之外的键」**静默丢弃**，与同函数「判定错位必须显形」
// 的契约口径自相矛盾。
func TestApplyConditionsDecisionKeyOwnership(t *testing.T) {
	v := conditionVersion(t)
	st, _ := NewRunState(v, "cond-run")
	st.Status = contract.StatusRunning
	st.Done = []StepID{"root"}
	base, err := BuildPlan(v, st, PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// ① Run 内：正常通过。
	if _, err := ApplyConditions(v, st, base, map[StepID]bool{
		"branch_a": true, "branch_b": true,
	}); err != nil {
		t.Fatalf("Run 内的判定键不应报错: %v", err)
	}

	// ② 版本内但不在本次执行集（root 已完成 ⇒ 落在 Skip）：显形。
	_, err = ApplyConditions(v, st, base, map[StepID]bool{
		"branch_a": true, "branch_b": true, "root": true,
	})
	if !errors.Is(err, ErrConditionNotApplicable) {
		t.Fatalf("不在本次执行集的判定键应报 ErrConditionNotApplicable: %v", err)
	}

	// ③ 版本外：报 ErrUnknownStep（对齐既有口径）。
	_, err = ApplyConditions(v, st, base, map[StepID]bool{
		"branch_a": true, "branch_b": true, "nope": true,
	})
	if !errors.Is(err, ErrUnknownStep) {
		t.Fatalf("版本外的判定键应报 ErrUnknownStep: %v", err)
	}

	// 既有 ErrUnexpectedCondition 不回归：Run 内、没有 When 的步骤给了判定。
	_, err = ApplyConditions(v, st, base, map[StepID]bool{
		"branch_a": true, "branch_b": true, "join": true,
	})
	if !errors.Is(err, ErrUnexpectedCondition) {
		t.Fatalf("给无条件步骤判定应仍报 ErrUnexpectedCondition: %v", err)
	}
}

func TestFiveNodeKindsPlanTogether(t *testing.T) {
	v := mustVersion(t,
		baseStep("agent", KindAgent),
		baseStep("external", KindExternalExecutor),
		baseStep("script", KindScript),
		baseStep("gate", KindHumanGate),
		Step{ID: "sub", Kind: KindSubWorkflow, Sub: &VersionRef{Definition: "child", Version: "v1"}},
	)
	st, _ := NewRunState(v, "five")
	p, err := BuildPlan(v, st, PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Run) != 5 || len(p.Waves) != 1 {
		t.Fatalf("五类节点应同波全跑: run=%v waves=%v", p.Run, p.Waves)
	}
	kinds := map[NodeKind]bool{}
	for _, s := range v.Steps() {
		kinds[s.Kind] = true
	}
	for _, k := range AllNodeKinds() {
		if !kinds[k] {
			t.Fatalf("夹具缺节点类别 %s", k)
		}
	}
}
