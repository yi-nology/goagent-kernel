package delegatetest

import (
	"context"
	"fmt"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// ── 结果构造器（契约场景的合成数据，不带任何领域词）────────────────────

func completedResult() delegate.Result {
	return delegate.Result{
		Lifecycle:    delegate.LifecycleCompleted,
		Completeness: delegate.CompletenessFull,
		Certainty:    delegate.CertaintyKnown,
	}
}

func partialResult(missing ...string) delegate.Result {
	return delegate.Result{
		Lifecycle:    delegate.LifecycleCompleted,
		Completeness: delegate.CompletenessPartial,
		Certainty:    delegate.CertaintyKnown,
		Missing:      missing,
	}
}

func uncertainResult() delegate.Result {
	return delegate.Result{
		Lifecycle:    delegate.LifecycleCompleted,
		Completeness: delegate.CompletenessFull,
		Certainty:    delegate.CertaintyUncertain,
		Reason:       "外部真实状态未知",
	}
}

// ── Sink 契约场景 ──────────────────────────────────────────────────────

// RunSink 跑终态接纳面的全部契约场景。
func RunSink(t *testing.T, factory SinkFactory) {
	t.Helper()
	if factory == nil {
		t.Fatal("SinkFactory 为 nil——接入套件必须提供按场景造 Sink 的工厂")
	}
	run := func(name string, check func(delegate.Sink) error) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			t.Helper()
			if err := check(factory(t)); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		})
	}
	run("begin_mints_attempt", checkBeginMintsAttempt)
	run("begin_after_terminal_rejected", checkBeginAfterTerminal)
	run("stale_attempt_rejected", checkStaleAttempt)
	run("terminal_sealed_once", checkTerminalSealed)
	run("partial_requires_missing", checkPartialRequiresMissing)
	run("uncertain_blocks_terminal", checkUncertainBlocksTerminal)
	run("retry_before_reconcile_rejected", checkRetryBeforeReconcile)
	run("reconcile_hit_writes_once", checkReconcileHit)
	run("reconcile_miss_stays_uncertain", checkReconcileMiss)
	run("cancel_vs_complete_single_winner", checkCancelVsComplete)
	run("rejected_and_unsupported_distinct", checkRejectedUnsupportedDistinct)
	run("unknown_execution_not_found", checkNotFound)
	run("usage_not_faked", checkNoFakeUsage)
}

// checkBeginMintsAttempt 同一 ExecutionID 上每次 Begin 都是一次接管：
// AttemptID 严格递增、Token 换新。
func checkBeginMintsAttempt(s delegate.Sink) error {
	ctx := context.Background()
	ref1, err := s.Begin(ctx, "begin-mints")
	if err != nil {
		return fmt.Errorf("首次 Begin 失败: %w", err)
	}
	if err := ref1.Validate(); err != nil {
		return fmt.Errorf("Begin 铸出的身份不自洽: %w", err)
	}
	ref2, err := s.Begin(ctx, "begin-mints")
	if err != nil {
		return fmt.Errorf("第二次 Begin 失败: %w", err)
	}
	if ref2.Attempt <= ref1.Attempt {
		return fmt.Errorf("AttemptID 没有严格递增：%d → %d", ref1.Attempt, ref2.Attempt)
	}
	if ref2.Token == ref1.Token {
		return errors.New("接管后 Token 没有换新（两个 Attempt 共用一枚围栏令牌）")
	}
	return nil
}

// checkBeginAfterTerminal 终态封口后不得再开新 Attempt。
func checkBeginAfterTerminal(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, "begin-after-terminal")
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, completedResult()); err != nil {
		return fmt.Errorf("落终态失败: %w", err)
	}
	if _, err := s.Begin(ctx, "begin-after-terminal"); !errors.Is(err, delegate.ErrSealed) {
		return fmt.Errorf("终态后 Begin 必须报 ErrSealed，实得 %v", err)
	}
	return nil
}

// checkStaleAttempt 接管后旧 Attempt 的提交必须被拒，且零写入。
func checkStaleAttempt(s delegate.Sink) error {
	ctx := context.Background()
	old, err := s.Begin(ctx, "stale")
	if err != nil {
		return err
	}
	cur, err := s.Begin(ctx, "stale")
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, old, completedResult()); !errors.Is(err, delegate.ErrStaleAttempt) {
		return fmt.Errorf("旧 Attempt 提交必须报 ErrStaleAttempt，实得 %v", err)
	}
	st, err := s.State(ctx, "stale")
	if err != nil {
		return err
	}
	if st.Terminal != nil {
		return errors.New("陈旧提交落下了终态（拒绝必须零写入）")
	}
	if st.Ref.Attempt != cur.Attempt {
		return fmt.Errorf("当前 Attempt 被陈旧提交改写：%d，期望 %d", st.Ref.Attempt, cur.Attempt)
	}
	if err := s.Accept(ctx, cur, completedResult()); err != nil {
		return fmt.Errorf("当前 Attempt 提交必须成功: %w", err)
	}
	return nil
}

// checkTerminalSealed 终态只落一次；第二次写（含取消）返回 ErrSealed 且不改写。
func checkTerminalSealed(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, "sealed")
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, completedResult()); err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, completedResult()); !errors.Is(err, delegate.ErrSealed) {
		return fmt.Errorf("第二次终态写必须报 ErrSealed，实得 %v", err)
	}
	if err := s.Cancel(ctx, ref); !errors.Is(err, delegate.ErrSealed) {
		return fmt.Errorf("终态后的取消必须报 ErrSealed，实得 %v", err)
	}
	st, err := s.State(ctx, "sealed")
	if err != nil {
		return err
	}
	if st.Terminal == nil || st.Terminal.Lifecycle != delegate.LifecycleCompleted {
		return errors.New("终态被第二次写覆盖（终态不是恰好一次）")
	}
	return nil
}

// checkPartialRequiresMissing 部分完成必须带缺失面；合法的部分完成必须可落。
func checkPartialRequiresMissing(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, "partial")
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, partialResult()); err == nil {
		return errors.New("Partial 缺缺失面必须被拒")
	}
	st, _ := s.State(ctx, "partial")
	if st.Terminal != nil {
		return errors.New("被拒的 Partial 落下了终态")
	}
	if err := s.Accept(ctx, ref, partialResult("未覆盖的范围")); err != nil {
		return fmt.Errorf("合法 Partial 必须被接纳: %w", err)
	}
	st, _ = s.State(ctx, "partial")
	if st.Terminal == nil || st.Terminal.Completeness != delegate.CompletenessPartial {
		return errors.New("合法 Partial 没有以 partial 落终态")
	}
	return nil
}

// checkUncertainBlocksTerminal 未知态不落终态；未知期间连已知结果也不得落
// （必须先把对账做完，否则就是在猜）。
