package sop

import (
	"encoding/json"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/artifact"
)

func artRef(id, content string) artifact.Ref {
	return artifact.NewRef(id, []byte(content))
}

// k03Version: a (root) / c (root) / b(dep a) / d(dep b,c)。
func k03Version(t *testing.T) *Version {
	t.Helper()
	return mustVersion(t,
		baseStep("a", KindScript),
		baseStep("c", KindScript),
		Step{ID: "b", Kind: KindScript, DependsOn: []StepID{"a"}},
		Step{ID: "d", Kind: KindScript, DependsOn: []StepID{"b", "c"}},
	)
}

func completeWith(t *testing.T, v *Version, st RunState, id StepID, rec StepRecord) RunState {
	t.Helper()
	st, err := st.BeginAttempt(v, id, 1)
	if err != nil {
		t.Fatalf("开始 %s 尝试失败: %v", id, err)
	}
	st, err = st.CompleteStepWithResult(v, id, 1, rec)
	if err != nil {
		t.Fatalf("收口 %s 失败: %v", id, err)
	}
	return st
}

func k03State(t *testing.T, v *Version) (RunState, map[StepID]artifact.Ref) {
	t.Helper()
	st, _ := NewRunState(v, "k03")
	st.Status = "running"
	ra, rc := artRef("a-1", "A1"), artRef("c-1", "C1")
	rb, rd := artRef("b-1", "B1"), artRef("d-1", "D1")
	st = completeWith(t, v, st, "a", StepRecord{Output: &ra})
	st = completeWith(t, v, st, "c", StepRecord{Output: &rc})
	st = completeWith(t, v, st, "b", StepRecord{Inputs: map[StepID]artifact.Ref{"a": ra}, Output: &rb})
	st = completeWith(t, v, st, "d", StepRecord{Inputs: map[StepID]artifact.Ref{"b": rb, "c": rc}, Output: &rd})
	current := map[StepID]artifact.Ref{"a": ra, "b": rb, "c": rc, "d": rd}
	return st, current
}

func TestInvalidateNoChange(t *testing.T) {
	v := k03Version(t)
	st, current := k03State(t, v)
	out, invalid, err := Invalidate(v, st, current, InvalidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(invalid) != 0 {
		t.Fatalf("未变化的产物不应失效: %v", invalid)
	}
	if len(out.Done) != 4 {
		t.Fatalf("完成集被误改: %v", out.Done)
	}
}

func TestInvalidateCascadesAndKeepsSibling(t *testing.T) {
	v := k03Version(t)
	st, current := k03State(t, v)
	// a 的产物被覆盖 ⇒ a、依赖 a 的 b、汇聚 d 失效；独立根 c 保留。
	current["a"] = artRef("a-2", "A2")
	out, invalid, err := Invalidate(v, st, current, InvalidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := []StepID{"a", "b", "d"}
	if len(invalid) != len(want) {
		t.Fatalf("失效集不对: %v", invalid)
	}
	for i := range want {
		if invalid[i] != want[i] {
			t.Fatalf("失效集顺序/内容不对: %v", invalid)
		}
	}
	if !out.IsDone("c") || out.IsDone("a") || out.IsDone("b") || out.IsDone("d") {
		t.Fatalf("完成集移除不对: %v", out.Done)
	}
	p, err := BuildPlan(v, out, PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Run) != 3 || p.Run[0] != "a" || p.Skip[0] != "c" {
		t.Fatalf("失效后的计划不对: run=%v skip=%v", p.Run, p.Skip)
	}
}

func TestInvalidateOutputOverwrite(t *testing.T) {
	v := k03Version(t)
	st, current := k03State(t, v)
	current["b"] = artRef("b-2", "B2") // b 的产出被外部覆盖
	_, invalid, err := Invalidate(v, st, current, InvalidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(invalid) != 2 || invalid[0] != "b" || invalid[1] != "d" {
		t.Fatalf("自身输出变化应失效 b 与下游 d: %v", invalid)
	}
}

func TestInvalidateFailClosed(t *testing.T) {
	v := k03Version(t)
	st, current := k03State(t, v)
	delete(current, "b") // 无法判定 b 的输入
	_, invalid, err := Invalidate(v, st, current, InvalidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(invalid) != 2 || invalid[0] != "b" || invalid[1] != "d" {
		t.Fatalf("缺输入应 fail-closed 失效: %v", invalid)
	}
	// 无记录：默认失效
	st2 := st.Clone()
	delete(st2.Records, "a")
	_, invalid, err = Invalidate(v, st2, current, InvalidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, id := range invalid {
		if id == "a" {
			found = true
		}
	}
	if !found {
		t.Fatalf("无记录默认应 fail-closed: %v", invalid)
	}
	// LegacyUnrecorded=true：不因缺记录失效
	_, invalid, err = Invalidate(v, st2, map[StepID]artifact.Ref{
		"a": *st.Records["a"].Output, "b": *st.Records["b"].Output,
		"c": *st.Records["c"].Output, "d": *st.Records["d"].Output,
	}, InvalidateOptions{LegacyUnrecorded: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(invalid) != 0 {
		t.Fatalf("旧状态兼容模式不应失效: %v", invalid)
	}
}

func TestInvalidateJSONRestart(t *testing.T) {
	v := k03Version(t)
	st, current := k03State(t, v)
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var restored RunState
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if err := restored.Validate(v); err != nil {
		t.Fatalf("重启后记录不合法: %v", err)
	}
	current["a"] = artRef("a-2", "A2")
	_, invalid, err := Invalidate(v, restored, current, InvalidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(invalid) != 3 {
		t.Fatalf("重启后失效判据丢失: %v", invalid)
	}
}

func TestInputDigestAndApproval(t *testing.T) {
	v := mustVersion(t,
		baseStep("a", KindScript),
		Step{ID: "g", Kind: KindHumanGate, DependsOn: []StepID{"a"}},
	)
	st, _ := NewRunState(v, "appr")
	st.Status = "running"
	ra := artRef("a-1", "A1")
	st = completeWith(t, v, st, "a", StepRecord{Output: &ra})
	st, err := st.BeginAttempt(v, "g", 2)
	if err != nil {
		t.Fatal(err)
	}
	current := map[StepID]artifact.Ref{"a": ra}
	digest, err := InputDigest(v, "g", current)
	if err != nil {
		t.Fatal(err)
	}
	binding := ApprovalBinding{Gate: "g", Attempt: 2, Input: digest}
	if err := CheckApproval(v, st, binding, current); err != nil {
		t.Fatalf("合法审批被拒: %v", err)
	}
	// Attempt 换代
	stale := binding
	stale.Attempt = 1
	if err := CheckApproval(v, st, stale, current); !errors.Is(err, ErrApprovalStale) {
		t.Fatalf("旧 Attempt 应报 ErrApprovalStale: %v", err)
	}
	// 输入变化
	changed := binding
	changed.Input = artifact.NewDigest([]byte("other"))
	if err := CheckApproval(v, st, changed, current); !errors.Is(err, ErrApprovalInputChanged) {
		t.Fatalf("输入变化应报 ErrApprovalInputChanged: %v", err)
	}
	// 缺输入
	if _, err := InputDigest(v, "g", nil); !errors.Is(err, ErrMissingInput) {
		t.Fatalf("缺输入应报 ErrMissingInput: %v", err)
	}
	// 非 Gate
	badGate := binding
	badGate.Gate = "a"
	if err := CheckApproval(v, st, badGate, current); err == nil {
		t.Fatal("非人工闸节点的审批应被拒")
	}
	// Gate 已完成
	stDone, _ := st.Clone().CompleteStep(v, "g", 2)
	if err := CheckApproval(v, stDone, binding, current); !errors.Is(err, ErrApprovalStale) {
		t.Fatalf("已完成 Gate 的审批应报 ErrApprovalStale: %v", err)
	}
	// 非法绑定
	if err := (ApprovalBinding{}).Validate(); err == nil {
		t.Fatal("空绑定应报错")
	}
	if err := (ApprovalBinding{Gate: "g", Attempt: 0, Input: digest}).Validate(); err == nil {
		t.Fatal("零 Attempt 应报错")
	}
}

func TestCheckRerun(t *testing.T) {
	plain := baseStep("a", KindScript)
	if err := CheckRerun(plain, RerunNone); err != nil {
		t.Fatalf("无外部副作用不应要求授权: %v", err)
	}
	side := plain
	side.ExternalSideEffect = true
	if err := CheckRerun(side, RerunNone); !errors.Is(err, ErrRerunUnauthorized) {
		t.Fatalf("未授权重跑应被拒: %v", err)
	}
	if err := CheckRerun(side, RerunAuthorized); err != nil {
		t.Fatalf("显式授权应通过: %v", err)
	}
	if err := CheckRerun(side, RerunReconciled); err != nil {
		t.Fatalf("对账后重跑应通过: %v", err)
	}
	if err := CheckRerun(side, RerunAuth("bogus")); err == nil {
		t.Fatal("词表外授权档位应报错")
	}
	for _, a := range AllRerunAuths() {
		if !a.Valid() {
			t.Fatalf("%q 未通过 Valid", a)
		}
	}
	if RerunAuth("bogus").Valid() {
		t.Fatal("词表外档位被判合法")
	}
}
