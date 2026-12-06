package delegate

import (
	"strings"
	"testing"
	"time"

	"github.com/oekit/pkg/errors"
)

func completedResult() Result {
	return Result{
		Lifecycle:    LifecycleCompleted,
		Completeness: CompletenessFull,
		Certainty:    CertaintyKnown,
		Summary:      "完成了",
	}
}

// TestUsageValidate 负值一律拒收（不得静默归零）。
func TestUsageValidate(t *testing.T) {
	good := Usage{InputTokens: 1, OutputTokens: 2, ToolCalls: 3, WallClock: time.Second, AmountMicros: 4}
	if err := good.Validate(); err != nil {
		t.Fatalf("合法用量不该报错: %v", err)
	}
	bad := []struct {
		name string
		u    Usage
	}{
		{"输入 token 为负", Usage{InputTokens: -1}},
		{"输出 token 为负", Usage{OutputTokens: -1}},
		{"工具次数为负", Usage{ToolCalls: -1}},
		{"墙钟为负", Usage{WallClock: -time.Second}},
		{"金额为负", Usage{AmountMicros: -1}},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			if err := c.u.Validate(); !errors.Is(err, ErrNegativeUsage) {
				t.Fatalf("负用量必须报 ErrNegativeUsage，实得 %v", err)
			}
		})
	}
}

// TestResultValidate 成对钉住：每条坏形态必须报，每种合法形态必须过。
// 只钉坏形态的话，一个「永远报错」的实现也能全绿。
func TestResultValidate(t *testing.T) {
	bad := []struct {
		name string
		res  Result
	}{
		{"生命周期不在词表", Result{Lifecycle: "ok", Certainty: CertaintyKnown}},
		{"缺可知性", Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessFull, Summary: "s"}},
		{"Completed 缺结论", Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessFull, Certainty: CertaintyKnown}},
		{"Completed 带 Failure", Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessFull, Certainty: CertaintyKnown, Summary: "s", Failure: "f"}},
		{"Completed 缺完整性", Result{Lifecycle: LifecycleCompleted, Certainty: CertaintyKnown, Summary: "s"}},
		{"Partial 缺缺失面", Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessPartial, Certainty: CertaintyKnown, Summary: "s"}},
		{"Partial 缺失面全空", Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessPartial, Certainty: CertaintyKnown, Summary: "s", Missing: []string{"  "}}},
		{"Full 带缺失面", Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessFull, Certainty: CertaintyKnown, Summary: "s", Missing: []string{"字段"}}},
		{"Failed 缺原因", Result{Lifecycle: LifecycleFailed, Certainty: CertaintyKnown}},
		{"Rejected 缺原因", Result{Lifecycle: LifecycleRejected, Certainty: CertaintyKnown}},
		{"Unsupported 缺原因", Result{Lifecycle: LifecycleUnsupported, Certainty: CertaintyKnown}},
		{"Failed 带完整性", Result{Lifecycle: LifecycleFailed, Certainty: CertaintyKnown, Failure: "f", Completeness: CompletenessFull}},
		{"Timeout 带缺失面", Result{Lifecycle: LifecycleTimeout, Certainty: CertaintyKnown, Missing: []string{"产物"}}},
		{"Cancelled 带完整性", Result{Lifecycle: LifecycleCancelled, Certainty: CertaintyKnown, Completeness: CompletenessPartial}},
		{"Running 带缺失面", Result{Lifecycle: LifecycleRunning, Certainty: CertaintyKnown, Missing: []string{"x"}}},
		{"负用量", Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessFull, Certainty: CertaintyKnown, Summary: "s", Usage: &Usage{InputTokens: -1}}},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			if err := c.res.Validate(); err == nil {
				t.Fatal("不自洽的结果必须报错")
			}
		})
	}

	good := []struct {
		name string
		res  Result
	}{
		{"完整成功", completedResult()},
		{"部分完成", Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessPartial, Certainty: CertaintyKnown, Summary: "做了一半", Missing: []string{"字段 A"}}},
		{"失败", Result{Lifecycle: LifecycleFailed, Certainty: CertaintyKnown, Failure: "编译不过"}},
		{"超时", Result{Lifecycle: LifecycleTimeout, Certainty: CertaintyKnown}},
		{"取消", Result{Lifecycle: LifecycleCancelled, Certainty: CertaintyKnown}},
		{"拒绝", Result{Lifecycle: LifecycleRejected, Certainty: CertaintyKnown, Failure: "超出授权"}},
		{"不支持", Result{Lifecycle: LifecycleUnsupported, Certainty: CertaintyKnown, Failure: "缺结构化输出"}},
		{"未知", Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessFull, Certainty: CertaintyUncertain, Summary: "外部说完成了但查不到"}},
		{"执行中快照", Result{Lifecycle: LifecycleRunning, Certainty: CertaintyKnown, Summary: "进行中"}},
	}
	for _, c := range good {
		t.Run(c.name, func(t *testing.T) {
			if err := c.res.Validate(); err != nil {
				t.Fatalf("合法结果不该报错: %+v -> %v", c.res, err)
			}
		})
	}
}

// TestResultProject 七值（加 REJECTED）投影：三轴组合各自落到哪个词。
func TestResultProject(t *testing.T) {
	cases := []struct {
		name string
		res  Result
		want Report
	}{
		{"完整成功", completedResult(), ReportCompleted},
		{"部分完成", Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessPartial, Certainty: CertaintyKnown, Summary: "s", Missing: []string{"x"}}, ReportPartial},
		{"失败", Result{Lifecycle: LifecycleFailed, Certainty: CertaintyKnown, Failure: "f"}, ReportFailed},
		{"超时", Result{Lifecycle: LifecycleTimeout, Certainty: CertaintyKnown}, ReportTimeout},
		{"取消", Result{Lifecycle: LifecycleCancelled, Certainty: CertaintyKnown}, ReportCancelled},
		{"拒绝", Result{Lifecycle: LifecycleRejected, Certainty: CertaintyKnown, Failure: "f"}, ReportRejected},
		{"不支持", Result{Lifecycle: LifecycleUnsupported, Certainty: CertaintyKnown, Failure: "f"}, ReportUnsupported},
		// 未知优先：Completed + Full + Uncertain 也**不得**投影成 COMPLETED。
		{"完成但未知", Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessFull, Certainty: CertaintyUncertain, Summary: "s"}, ReportUncertain},
		{"失败但未知", Result{Lifecycle: LifecycleFailed, Certainty: CertaintyUncertain, Failure: "f"}, ReportUncertain},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.res.Project()
			if err != nil {
				t.Fatalf("投影不该报错: %v", err)
			}
			if got != c.want {
				t.Fatalf("投影 = %q，期望 %q", got, c.want)
			}
		})
	}

	// 非终局态不投影：投影会逼出一个不存在的报告词。
	if _, err := (Result{Lifecycle: LifecycleRunning, Certainty: CertaintyKnown}).Project(); !errors.Is(err, ErrNotTerminal) {
		t.Fatalf("非终局态必须报 ErrNotTerminal，实得 %v", err)
	}
	// 投影前先校验：坏结果不得被投影成任何词。
	if _, err := (Result{Lifecycle: LifecycleCompleted, Certainty: CertaintyKnown}).Project(); err == nil {
		t.Fatal("不自洽的结果不得投影")
	}
}

// TestReportVocab 报告词表与 Valid 双向一致；REJECTED 不得并入 FAILED。
func TestReportVocab(t *testing.T) {
	all := AllReports()
	if len(all) != 8 {
		t.Fatalf("报告词应恰为 8 个（七值 + REJECTED），实得 %d: %v", len(all), all)
	}
	seen := map[Report]bool{}
	for _, r := range all {
		if !r.Valid() {
			t.Errorf("AllReports 里的 %q 必须 Valid", r)
		}
		if seen[r] {
			t.Errorf("AllReports 出现重复取值 %q", r)
		}
		seen[r] = true
	}
	for _, r := range []Report{ReportCompleted, ReportPartial, ReportFailed, ReportTimeout,
		ReportCancelled, ReportRejected, ReportUnsupported, ReportUncertain} {
		if !seen[r] {
			t.Errorf("AllReports 漏掉了合法报告词 %q", r)
		}
	}
	for _, r := range []Report{"", "completed", "OK"} {
		if r.Valid() {
			t.Errorf("词表外取值 %q 不得 Valid", r)
		}
	}
	all[0] = Report("hacked")
	if AllReports()[0] != ReportCompleted {
		t.Fatal("AllReports 返回了共享切片")
	}
	if ReportRejected == ReportFailed {
		t.Fatal("拒绝执行不得与失败合并（委托方会去修不存在的缺陷）")
	}
}

// TestRequiresReconcile 未知态必须可识别，且与失败区分。
func TestRequiresReconcile(t *testing.T) {
	unknown := Result{Lifecycle: LifecycleFailed, Certainty: CertaintyUncertain, Failure: "f"}
	if !unknown.RequiresReconcile() {
		t.Fatal("Uncertain 必须要求对账")
	}
	known := completedResult()
	if known.RequiresReconcile() {
		t.Fatal("Known 不得要求对账")
	}
}

// TestResultValidateErrorNamesLifecycle 错误文本必须点名是哪条规则失败，
// 否则宿主在「重试 / 改需求 / 补能力」之间无从选择。
func TestResultValidateErrorNamesLifecycle(t *testing.T) {
	err := (Result{Lifecycle: LifecycleRejected, Certainty: CertaintyKnown}).Validate()
	if err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("Rejected 缺原因的错误必须点名 rejected，实得 %v", err)
	}
}
