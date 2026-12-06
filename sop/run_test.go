package sop

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/contract"
)

func mustVersion(t *testing.T, steps ...Step) *Version {
	t.Helper()
	v, err := NewVersion("def", "v1", steps)
	if err != nil {
		t.Fatalf("建版本失败: %v", err)
	}
	return v
}

func TestNewRunState(t *testing.T) {
	v := mustVersion(t, baseStep("a", KindScript))
	st, err := NewRunState(v, "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if st.RunID != "run-1" || st.Definition != "def" || st.Version != "v1" ||
		st.VersionDigest != v.Digest() || st.Status != contract.StatusCreated {
		t.Fatalf("运行状态初始值不对: %+v", st)
	}
	if err := st.Validate(v); err != nil {
		t.Fatalf("初始状态校验失败: %v", err)
	}
	if _, err := NewRunState(nil, "r"); err == nil {
		t.Fatalf("nil 版本应报错")
	}
	if _, err := NewRunState(v, " "); err == nil {
		t.Fatalf("空 RunID 应报错")
	}
}

func TestRunStateValidate(t *testing.T) {
	v := mustVersion(t, baseStep("a", KindScript), baseStep("b", KindScript))
	good, _ := NewRunState(v, "r")
	cases := []struct {
		name string
		mut  func(*RunState)
		want string
	}{
		{name: "缺 RunID", mut: func(s *RunState) { s.RunID = "" }, want: "缺 RunID"},
		{name: "定义不匹配", mut: func(s *RunState) { s.Definition = "other" }, want: "运行状态与版本不匹配"},
		{name: "版本不匹配", mut: func(s *RunState) { s.Version = "v2" }, want: "运行状态与版本不匹配"},
		{name: "摘要不匹配", mut: func(s *RunState) { s.VersionDigest = "deadbeef" }, want: "版本摘要"},
		{name: "完成集含未知步骤", mut: func(s *RunState) { s.Done = []StepID{"missing"} }, want: "版本外步骤"},
		{name: "完成集重复", mut: func(s *RunState) { s.Done = []StepID{"a", "a"} }, want: "重复步骤"},
		{name: "尝试号为零", mut: func(s *RunState) { s.Attempts = map[StepID]AttemptID{"a": 0} }, want: "尝试号为 0"},
		{name: "尝试记录含未知步骤", mut: func(s *RunState) { s.Attempts = map[StepID]AttemptID{"x": 1} }, want: "版本外步骤"},
		{name: "跳过集含版本外步骤", mut: func(s *RunState) { s.Skipped = []StepID{"x"} }, want: "跳过集含版本外步骤"},
		{name: "跳过集未计入完成集", mut: func(s *RunState) { s.Skipped = []StepID{"a"} }, want: "跳过必须同时计入 Done"},
		{name: "跳过集重复", mut: func(s *RunState) { s.Done = []StepID{"a"}; s.Skipped = []StepID{"a", "a"} }, want: "跳过集含重复步骤"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := good.Clone()
			tc.mut(&st)
			err := st.Validate(v)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("期望错误含 %q，实际 %v", tc.want, err)
			}
		})
	}
}

func TestAttemptLifecycle(t *testing.T) {
	v := mustVersion(t, baseStep("a", KindScript), baseStep("b", KindScript))
	st, _ := NewRunState(v, "run-1")

	// 首次尝试
	st, err := st.BeginAttempt(v, "a", 5)
	if err != nil {
		t.Fatalf("首次尝试失败: %v", err)
	}
	if st.AttemptOf("a") != 5 {
		t.Fatalf("尝试号未记录: %d", st.AttemptOf("a"))
	}
	// 旧尝试结果被拒
	if err := st.AcceptResult("a", 4); !errors.Is(err, ErrStaleAttempt) {
		t.Fatalf("旧尝试应被拒: %v", err)
	}
	if err := st.AcceptResult("a", 5); err != nil {
		t.Fatalf("当前尝试结果被误拒: %v", err)
	}
	// 收口
	st, err = st.CompleteStep(v, "a", 5)
	if err != nil {
		t.Fatalf("收口失败: %v", err)
	}
	if !st.IsDone("a") {
		t.Fatalf("步骤未记完成")
	}
	// 重复结果被拒
	if err := st.AcceptResult("a", 5); !errors.Is(err, ErrStepDone) {
		t.Fatalf("完成后的结果应被拒: %v", err)
	}
	// 未重开不得再尝试
	if _, err := st.BeginAttempt(v, "a", 6); !errors.Is(err, ErrStepDone) {
		t.Fatalf("未重开的已完成步骤不得再尝试: %v", err)
	}
	// 重开：完成集移除，尝试记录保留
	st, err = st.Reopen(v, "a")
	if err != nil {
		t.Fatal(err)
	}
	if st.IsDone("a") {
		t.Fatalf("重开后仍在完成集")
	}
	if st.AttemptOf("a") != 5 {
		t.Fatalf("重开不应丢弃尝试记录（换代判据）: %d", st.AttemptOf("a"))
	}
	// 新尝试必须严格递增
	if _, err := st.BeginAttempt(v, "a", 5); !errors.Is(err, ErrAttemptNotMonotonic) {
		t.Fatalf("同号尝试应被拒: %v", err)
	}
	st, err = st.BeginAttempt(v, "a", 6)
	if err != nil {
		t.Fatalf("换代尝试失败: %v", err)
	}
	oldView := st.Clone()
	st, err = st.CompleteStep(v, "a", 6)
	if err != nil {
		t.Fatal(err)
	}
	// 旧 Attempt 的迟到结果被拒（当前尝试已到 6）
	if err := oldView.AcceptResult("a", 5); !errors.Is(err, ErrStaleAttempt) {
		t.Fatalf("旧尝试结果应被拒: %v", err)
	}
	if err := st.AcceptResult("b", 1); !errors.Is(err, ErrStaleAttempt) {
		t.Fatalf("未开始的步骤不应接受结果: %v", err)
	}
}

func TestBeginAttemptGuards(t *testing.T) {
	v := mustVersion(t, baseStep("a", KindScript))
	st, _ := NewRunState(v, "r")
	if _, err := st.BeginAttempt(v, "missing", 1); !errors.Is(err, ErrUnknownStep) {
		t.Fatalf("未知步骤应报 ErrUnknownStep: %v", err)
	}
	if _, err := st.BeginAttempt(v, "a", 0); err == nil {
		t.Fatalf("零尝试号应报错")
	}
	// 非法状态先被 Validate 拦住
	bad := st.Clone()
	bad.Version = "other"
	if _, err := bad.BeginAttempt(v, "a", 1); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("版本不匹配应被拒: %v", err)
	}
}

func TestMarkSkippedAndReopen(t *testing.T) {
	v := mustVersion(t, baseStep("a", KindScript), baseStep("b", KindScript))
	st, _ := NewRunState(v, "r")
	st, err := st.MarkSkipped(v, "a")
	if err != nil {
		t.Fatal(err)
	}
	if !st.IsDone("a") {
		t.Fatalf("跳过应计完成")
	}
	if st.AttemptOf("a") != 0 {
		t.Fatalf("跳过不应产生尝试")
	}
	// 幂等
	again, err := st.MarkSkipped(v, "a")
	if err != nil || len(again.Done) != 1 {
		t.Fatalf("重复记跳过应幂等: %+v err=%v", again.Done, err)
	}
	if _, err := st.MarkSkipped(v, "missing"); !errors.Is(err, ErrUnknownStep) {
		t.Fatalf("未知步骤应报错: %v", err)
	}
	// 正常完成的步骤不能改记为跳过。
	stB, _ := st.BeginAttempt(v, "b", 1)
	stB, _ = stB.CompleteStep(v, "b", 1)
	if _, err := stB.MarkSkipped(v, "b"); !errors.Is(err, ErrStepDone) {
		t.Fatalf("正常完成的步骤改记跳过应报 ErrStepDone: %v", err)
	}
	// Reopen 同时清 Done 与 Skipped。
	stA, _ := st.Reopen(v, "a")
	if stA.IsDone("a") || stA.IsSkipped("a") {
		t.Fatalf("重开后 Skipped 未清: %+v", stA)
	}
	if _, err := st.Reopen(v, "missing"); !errors.Is(err, ErrUnknownStep) {
		t.Fatalf("重开未知步骤应报错: %v", err)
	}
}

func TestRunStateJSONRestart(t *testing.T) {
	v := mustVersion(t, baseStep("a", KindScript), baseStep("b", KindScript), baseStep("c", KindScript))
	st, _ := NewRunState(v, "restart-1")
	st, _ = st.BeginAttempt(v, "a", 9)
	st, _ = st.CompleteStep(v, "a", 9)
	st, _ = st.BeginAttempt(v, "b", 4)
	st, _ = st.MarkSkipped(v, "c")
	st.Status = contract.StatusRunning

	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var restored RunState
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if err := restored.Validate(v); err != nil {
		t.Fatalf("重启后状态不合法: %v", err)
	}
	if !restored.IsDone("a") || restored.AttemptOf("a") != 9 || restored.AttemptOf("b") != 4 {
		t.Fatalf("重启后完成集/尝试归属丢失: %+v", restored)
	}
	if !restored.IsSkipped("c") {
		t.Fatalf("重启后跳过语义丢失: %+v", restored.Skipped)
	}
	// 在途 Attempt 的归属：旧尝试迟到结果被拒
	if err := restored.AcceptResult("b", 3); !errors.Is(err, ErrStaleAttempt) {
		t.Fatalf("重启后旧尝试结果应被拒: %v", err)
	}
	if err := restored.AcceptResult("b", 4); err != nil {
		t.Fatalf("重启后当前尝试结果应接受: %v", err)
	}
}

func TestCloneIsIndependent(t *testing.T) {
	v := mustVersion(t, baseStep("a", KindScript))
	st, _ := NewRunState(v, "r")
	st, _ = st.BeginAttempt(v, "a", 1)
	clone := st.Clone()
	clone.Attempts["a"] = 2
	clone.Done = append(clone.Done, "a")
	if st.AttemptOf("a") != 1 || st.IsDone("a") {
		t.Fatalf("Clone 与源共享可变容器: %+v", st)
	}
}
