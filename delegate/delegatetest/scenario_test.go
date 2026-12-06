package delegatetest

import (
	"context"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// TestScenarioMatrix ADR-0012 的 15 场景矩阵：每一行都有一条可复跑的判据。
//
// 这张表是「共享套件覆盖了什么」的声明面。行号与 ADR 的矩阵一致，改动
// 场景时两边一起改——只改一边，下一个读者会以为覆盖还在。
func TestScenarioMatrix(t *testing.T) {
	ctx := context.Background()

	t.Run("01_normal_complete", func(t *testing.T) {
		h := NewResumableHarness(Script{Outcomes: []delegate.Result{completedResult("完成")}})
		ref, err := h.Submit(ctx, standardRequest())
		if err != nil {
			t.Fatal(err)
		}
		res, err := h.Query(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		report, err := res.Project()
		if err != nil || report != delegate.ReportCompleted {
			t.Fatalf("正常完成应投影 COMPLETED，实得 %q (%v)", report, err)
		}
		s := NewFakeSink()
		sref, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "s01"})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Accept(ctx, sref, res); err != nil {
			t.Fatalf("正常完成必须可落终态: %v", err)
		}
	})

	t.Run("02_partial_complete", func(t *testing.T) {
		res := partialResult("做了一半", "字段 A")
		report, err := res.Project()
		if err != nil || report != delegate.ReportPartial {
			t.Fatalf("部分完成应投影 PARTIAL，实得 %q (%v)", report, err)
		}
		s := NewFakeSink()
		sref, _ := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "s02"})
		if err := s.Accept(ctx, sref, res); err != nil {
			t.Fatalf("部分完成必须携带缺失面后被接纳: %v", err)
		}
	})

	t.Run("03_failed", func(t *testing.T) {
		res := delegate.Result{Lifecycle: delegate.LifecycleFailed, Certainty: delegate.CertaintyKnown, Failure: "编译不过"}
		report, err := res.Project()
		if err != nil || report != delegate.ReportFailed {
			t.Fatalf("失败应投影 FAILED，实得 %q (%v)", report, err)
		}
	})

	t.Run("04_timeout", func(t *testing.T) {
		res := delegate.Result{Lifecycle: delegate.LifecycleTimeout, Certainty: delegate.CertaintyKnown}
		report, err := res.Project()
		if err != nil || report != delegate.ReportTimeout {
			t.Fatalf("超时应投影 TIMEOUT，实得 %q (%v)", report, err)
		}
	})

	t.Run("05_cancel_vs_complete", func(t *testing.T) {
		if err := checkCancelVsComplete(NewFakeSink()); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("06_rejected", func(t *testing.T) {
		res := delegate.Result{Lifecycle: delegate.LifecycleRejected, Certainty: delegate.CertaintyKnown, Failure: "超出授权"}
		report, err := res.Project()
		if err != nil || report != delegate.ReportRejected {
			t.Fatalf("拒绝应投影 REJECTED（不得并入 FAILED），实得 %q (%v)", report, err)
		}
	})

	t.Run("07_unsupported", func(t *testing.T) {
		res := delegate.Result{Lifecycle: delegate.LifecycleUnsupported, Certainty: delegate.CertaintyKnown, Failure: "不提供结构化输出"}
		report, err := res.Project()
		if err != nil || report != delegate.ReportUnsupported {
			t.Fatalf("能力缺失应投影 UNSUPPORTED（不得并入 FAILED），实得 %q (%v)", report, err)
		}
	})

	t.Run("08_resume_unsupported", func(t *testing.T) {
		h := NewNonResumableHarness(Script{Outcomes: []delegate.Result{completedResult("完成")}})
		req := standardRequest()
		req.Resume = true
		ref, err := h.Submit(ctx, req)
		if !errors.Is(err, delegate.ErrResumeUnsupported) {
			t.Fatalf("不可恢复执行体的续跑请求必须报 ErrResumeUnsupported，实得 %v", err)
		}
		if ref.AttemptID != 0 || ref.ExecutionID != "" {
			t.Fatalf("拒绝续跑时不得铸造新 Attempt（禁止重跑冒充续跑）: %+v", ref)
		}
		// 可选续跑：执行体显式声明 Supported 后同一请求可提交。
		ok := NewResumableHarness(Script{Outcomes: []delegate.Result{completedResult("完成")}})
		if _, err := ok.Submit(ctx, req); err != nil {
			t.Fatalf("声明支持续跑时必须接受续跑请求: %v", err)
		}
	})

	t.Run("09_duplicate_events", func(t *testing.T) {
		s := NewFakeSink()
		ref, _ := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "s09"})
		res := completedResult("完成")
		if err := s.Accept(ctx, ref, res); err != nil {
			t.Fatal(err)
		}
		if err := s.Accept(ctx, ref, res); !errors.Is(err, delegate.ErrSealed) {
			t.Fatalf("重复事件必须被终态闸吸收（ErrSealed），实得 %v", err)
		}
		st, _ := s.State(ctx, "s09")
		if st.Terminal == nil || st.Terminal.Summary != "完成" {
			t.Fatal("重复事件改写了终态")
		}
		if err := checkDuplicateQueryStable(NewResumableHarness(Script{
			Outcomes: []delegate.Result{completedResult("完成")},
		})); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("10_executor_death_takeover", func(t *testing.T) {
		s := NewFakeSink()
		old, _ := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "s10"})
		cur, _ := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "s10"})
		if cur.AttemptID <= old.AttemptID {
			t.Fatal("接管必须换代")
		}
		if err := s.Accept(ctx, old, completedResult("已死执行器")); !errors.Is(err, delegate.ErrStaleAttempt) {
			t.Fatalf("旧执行器提交必须被拒，实得 %v", err)
		}
		if err := s.Accept(ctx, cur, completedResult("接管者")); err != nil {
			t.Fatalf("接管者提交必须成功: %v", err)
		}
	})

	t.Run("11_stale_result", func(t *testing.T) {
		if err := checkStaleAttempt(NewFakeSink()); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("12_uncertain", func(t *testing.T) {
		if err := checkUncertainBlocksTerminal(NewFakeSink()); err != nil {
			t.Fatal(err)
		}
		if err := checkRetryBeforeReconcile(NewFakeSink()); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("13_reconcile_hit", func(t *testing.T) {
		if err := checkReconcileHit(NewFakeSink()); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("14_reconcile_miss", func(t *testing.T) {
		if err := checkReconcileMiss(NewFakeSink()); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("15_no_usage_report", func(t *testing.T) {
		caps := defaultCapabilities(delegate.ResumeSupported)
		caps.UsageReporting = false
		h := NewFakeHarness(caps, Script{Outcomes: []delegate.Result{completedResult("完成")}})
		ref, err := h.Submit(ctx, standardRequest())
		if err != nil {
			t.Fatal(err)
		}
		res, err := h.Query(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		if res.Usage != nil {
			t.Fatal("不回报用量的执行体不得补零")
		}
	})
}
