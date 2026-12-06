package delegatetest

import (
	"context"
	"fmt"
	"sync"

	"github.com/oekit/concurrency/async"
	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// ── 结果构造器（契约场景的合成数据，不带任何领域词）────────────────────

func completedResult(summary string) delegate.Result {
	return delegate.Result{
		Lifecycle:    delegate.LifecycleCompleted,
		Completeness: delegate.CompletenessFull,
		Certainty:    delegate.CertaintyKnown,
		Summary:      summary,
	}
}

func partialResult(summary string, missing ...string) delegate.Result {
	return delegate.Result{
		Lifecycle:    delegate.LifecycleCompleted,
		Completeness: delegate.CompletenessPartial,
		Certainty:    delegate.CertaintyKnown,
		Summary:      summary,
		Missing:      missing,
	}
}

func uncertainResult() delegate.Result {
	return delegate.Result{
		Lifecycle:    delegate.LifecycleCompleted,
		Completeness: delegate.CompletenessFull,
		Certainty:    delegate.CertaintyUncertain,
		Summary:      "已提交，但外部真实状态未知",
	}
}

// ── Sink 契约场景 ──────────────────────────────────────────────────────

// checkBeginMintsAttempt 同一 ExecutionID 上每次 Begin 都是一次接管：
// AttemptID 严格递增、Token 换新。
func checkBeginMintsAttempt(s delegate.Sink) error {
	ctx := context.Background()
	ref1, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "begin-mints"})
	if err != nil {
		return fmt.Errorf("首次 Begin 失败: %w", err)
	}
	if err := ref1.Validate(); err != nil {
		return fmt.Errorf("Begin 铸出的身份不自洽: %w", err)
	}
	ref2, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "begin-mints"})
	if err != nil {
		return fmt.Errorf("第二次 Begin 失败: %w", err)
	}
	if ref2.AttemptID <= ref1.AttemptID {
		return fmt.Errorf("AttemptID 没有严格递增：%d → %d", ref1.AttemptID, ref2.AttemptID)
	}
	if ref2.Token == ref1.Token {
		return errors.New("接管后 Token 没有换新（两个 Attempt 共用一枚围栏令牌）")
	}
	return nil
}

// checkBeginAfterTerminal 终态封口后不得再开新 Attempt。
func checkBeginAfterTerminal(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "begin-after-terminal"})
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, completedResult("执行结束")); err != nil {
		return fmt.Errorf("落终态失败: %w", err)
	}
	if _, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "begin-after-terminal"}); !errors.Is(err, delegate.ErrSealed) {
		return fmt.Errorf("终态后 Begin 必须报 ErrSealed，实得 %v", err)
	}
	return nil
}

// checkStaleAttempt 接管后旧 Attempt 的提交必须被拒，且零写入。
func checkStaleAttempt(s delegate.Sink) error {
	ctx := context.Background()
	old, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "stale"})
	if err != nil {
		return err
	}
	cur, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "stale"})
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, old, completedResult("旧 attempt")); !errors.Is(err, delegate.ErrStaleAttempt) {
		return fmt.Errorf("旧 Attempt 提交必须报 ErrStaleAttempt，实得 %v", err)
	}
	st, err := s.State(ctx, "stale")
	if err != nil {
		return err
	}
	if st.Terminal != nil {
		return errors.New("陈旧提交落下了终态（拒绝必须零写入）")
	}
	if st.Ref.AttemptID != cur.AttemptID {
		return fmt.Errorf("当前 Attempt 被陈旧提交改写：%d，期望 %d", st.Ref.AttemptID, cur.AttemptID)
	}
	if err := s.Accept(ctx, cur, completedResult("新 attempt")); err != nil {
		return fmt.Errorf("当前 Attempt 提交必须成功: %w", err)
	}
	return nil
}

// checkTerminalSealed 终态只落一次；第二次写（含取消）返回 ErrSealed 且不改写。
func checkTerminalSealed(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "sealed"})
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, completedResult("第一次")); err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, completedResult("第二次")); !errors.Is(err, delegate.ErrSealed) {
		return fmt.Errorf("第二次终态写必须报 ErrSealed，实得 %v", err)
	}
	if err := s.Cancel(ctx, ref); !errors.Is(err, delegate.ErrSealed) {
		return fmt.Errorf("终态后的取消必须报 ErrSealed，实得 %v", err)
	}
	st, err := s.State(ctx, "sealed")
	if err != nil {
		return err
	}
	if st.Terminal == nil || st.Terminal.Summary != "第一次" {
		return errors.New("终态被第二次写覆盖（终态不是恰好一次）")
	}
	return nil
}

// checkPartialRequiresMissing 部分完成必须带缺失面；合法的部分完成投影成 PARTIAL。
func checkPartialRequiresMissing(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "partial"})
	if err != nil {
		return err
	}
	bad := partialResult("做了一半")
	if err := s.Accept(ctx, ref, bad); err == nil {
		return errors.New("Partial 缺缺失面必须被拒")
	}
	st, _ := s.State(ctx, "partial")
	if st.Terminal != nil {
		return errors.New("被拒的 Partial 落下了终态")
	}
	good := partialResult("做了一半", "字段 A")
	if err := s.Accept(ctx, ref, good); err != nil {
		return fmt.Errorf("合法 Partial 必须被接纳: %w", err)
	}
	st, _ = s.State(ctx, "partial")
	if st.Terminal == nil {
		return errors.New("合法 Partial 没有落终态")
	}
	report, err := st.Terminal.Project()
	if err != nil {
		return err
	}
	if report != delegate.ReportPartial {
		return fmt.Errorf("partial 投影 = %q，期望 PARTIAL", report)
	}
	return nil
}

// checkUncertainBlocksTerminal 未知态不落终态；未知期间连已知结果也不得落
// （必须先把对账做完，否则就是在猜）。
func checkUncertainBlocksTerminal(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "uncertain-state-case"})
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, uncertainResult()); !errors.Is(err, delegate.ErrUncertain) {
		return fmt.Errorf("未知结果必须报 ErrUncertain，实得 %v", err)
	}
	st, err := s.State(ctx, "uncertain-state-case")
	if err != nil {
		return err
	}
	if !st.Uncertain || st.Terminal != nil {
		return fmt.Errorf("未知态没有记下（uncertain=%v terminal=%v）", st.Uncertain, st.Terminal != nil)
	}
	if err := s.Accept(ctx, ref, completedResult("直接宣布完成")); !errors.Is(err, delegate.ErrUncertain) {
		return fmt.Errorf("未知态下提交已知结果必须仍报 ErrUncertain（对账前不许猜），实得 %v", err)
	}
	st, _ = s.State(ctx, "uncertain-state-case")
	if st.Terminal != nil {
		return errors.New("未知态下直接落了终态（跳过了对账）")
	}
	return nil
}

// checkRetryBeforeReconcile 未知态下换代重试（Begin）必须被拒；对账命中后
// 执行已终局，Begin 报 ErrSealed（不是 ERRUncertain，也不是成功）。
func checkRetryBeforeReconcile(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "retry-before-reconcile"})
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, uncertainResult()); !errors.Is(err, delegate.ErrUncertain) {
		return fmt.Errorf("准备未知态失败: %v", err)
	}
	if _, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "retry-before-reconcile"}); !errors.Is(err, delegate.ErrUncertain) {
		return fmt.Errorf("对账前换代重试必须报 ErrUncertain，实得 %v", err)
	}
	if err := s.Reconcile(ctx, ref, completedResult("对账命中")); err != nil {
		return fmt.Errorf("对账命中必须落终态: %w", err)
	}
	if _, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "retry-before-reconcile"}); !errors.Is(err, delegate.ErrSealed) {
		return fmt.Errorf("对账命中后 Begin 必须报 ErrSealed（执行已终局），实得 %v", err)
	}
	return nil
}

// checkReconcileHit 对账命中落一次终态；二次对账返回 ErrSealed。
func checkReconcileHit(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "reconcile-hit"})
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, uncertainResult()); !errors.Is(err, delegate.ErrUncertain) {
		return err
	}
	if err := s.Reconcile(ctx, ref, completedResult("查到了")); err != nil {
		return fmt.Errorf("对账命中必须成功: %w", err)
	}
	st, err := s.State(ctx, "reconcile-hit")
	if err != nil {
		return err
	}
	if st.Terminal == nil || st.Terminal.Summary != "查到了" || st.Uncertain {
		return errors.New("对账命中没有落终态，或未知态没有清除")
	}
	if err := s.Reconcile(ctx, ref, completedResult("第二次")); !errors.Is(err, delegate.ErrSealed) {
		return fmt.Errorf("二次对账必须报 ErrSealed，实得 %v", err)
	}
	return nil
}

// checkReconcileMiss 对账未命中保持未知态：不猜成功、不猜失败、不落终态。
func checkReconcileMiss(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "reconcile-miss"})
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, uncertainResult()); !errors.Is(err, delegate.ErrUncertain) {
		return err
	}
	if err := s.Reconcile(ctx, ref, uncertainResult()); !errors.Is(err, delegate.ErrUncertain) {
		return fmt.Errorf("对账未命中必须报 ErrUncertain，实得 %v", err)
	}
	st, err := s.State(ctx, "reconcile-miss")
	if err != nil {
		return err
	}
	if !st.Uncertain || st.Terminal != nil {
		return errors.New("对账未命中后必须保持未知态且无终态")
	}
	return nil
}

// checkCancelVsComplete 取消与完成竞争恰好一个赢家，输家必须被明确拒绝。
//
// 并发场景不靠「撞时序」：每轮只判「恰好一个 nil、另一个是 ErrSealed」，
// 哪个赢都合法——不变量是确定性的，赢家不是。
func checkCancelVsComplete(s delegate.Sink) error {
	ctx := context.Background()
	const rounds = 16
	for i := 0; i < rounds; i++ {
		id := delegate.ExecutionID(fmt.Sprintf("race-%d", i))
		ref, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: id})
		if err != nil {
			return err
		}
		errs := make(chan error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		async.GoSafe(func() { defer wg.Done(); errs <- s.Accept(ctx, ref, completedResult("完成")) })
		async.GoSafe(func() { defer wg.Done(); errs <- s.Cancel(ctx, ref) })
		wg.Wait()
		close(errs)
		nils := 0
		for err := range errs {
			switch {
			case err == nil:
				nils++
			case errors.Is(err, delegate.ErrSealed):
				// 输家必须能判定自己是「被终态闸拒绝」，不是笼统失败。
			default:
				return fmt.Errorf("%s: 输家错误不可判定：%v（必须是 ErrSealed）", id, err)
			}
		}
		if nils != 1 {
			return fmt.Errorf("%s: 取消与完成竞争出现 %d 个赢家（必须恰好 1 个）", id, nils)
		}
		st, err := s.State(ctx, id)
		if err != nil {
			return err
		}
		if st.Terminal == nil {
			return fmt.Errorf("%s: 竞争结束却没有终态", id)
		}
		if st.Terminal.Lifecycle != delegate.LifecycleCompleted && st.Terminal.Lifecycle != delegate.LifecycleCancelled {
			return fmt.Errorf("%s: 终态只能是完成或取消，实得 %q", id, st.Terminal.Lifecycle)
		}
	}
	return nil
}

// checkRejectedUnsupportedDistinct 拒绝执行与能力缺失必须各自可辨认，
// 且都**不得**投影成 FAILED（修法完全不同：改需求 vs 补能力）。
func checkRejectedUnsupportedDistinct(s delegate.Sink) error {
	ctx := context.Background()
	rejRef, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "rejected-case"})
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, rejRef, delegate.Result{
		Lifecycle: delegate.LifecycleRejected,
		Certainty: delegate.CertaintyKnown,
		Failure:   "超出授权范围",
	}); err != nil {
		return fmt.Errorf("拒绝执行必须可接纳: %w", err)
	}
	unsupRef, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "unsupported-case"})
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, unsupRef, delegate.Result{
		Lifecycle: delegate.LifecycleUnsupported,
		Certainty: delegate.CertaintyKnown,
		Failure:   "不提供结构化输出",
	}); err != nil {
		return fmt.Errorf("能力缺失必须可接纳: %w", err)
	}
	rej, _ := s.State(ctx, "rejected-case")
	unsup, _ := s.State(ctx, "unsupported-case")
	rejReport, err := rej.Terminal.Project()
	if err != nil {
		return err
	}
	unsupReport, err := unsup.Terminal.Project()
	if err != nil {
		return err
	}
	if rejReport != delegate.ReportRejected || unsupReport != delegate.ReportUnsupported {
		return fmt.Errorf("拒绝/缺失投影 = %q/%q，期望 REJECTED/UNSUPPORTED", rejReport, unsupReport)
	}
	if rejReport == delegate.ReportFailed || unsupReport == delegate.ReportFailed {
		return errors.New("拒绝执行或能力缺失被投影成了 FAILED")
	}
	return nil
}

// checkNotFound 未 Begin 过的 ExecutionID 必须 ErrNotFound（不是零值状态）。
func checkNotFound(s delegate.Sink) error {
	if _, err := s.State(context.Background(), "never-begun"); !errors.Is(err, delegate.ErrNotFound) {
		return fmt.Errorf("未知执行必须报 ErrNotFound，实得 %v", err)
	}
	return nil
}

// checkNoFakeUsage 外部未回报用量时，状态里的 Usage 必须仍是 nil——
// 补零会让费用报表出现一批看起来真实存在的零。
func checkNoFakeUsage(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, delegate.BeginRequest{ExecutionID: "no-usage"})
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, completedResult("没有回报用量")); err != nil {
		return err
	}
	st, err := s.State(ctx, "no-usage")
	if err != nil {
		return err
	}
	if st.Terminal == nil {
		return errors.New("没有终态")
	}
	if st.Terminal.Usage != nil {
		return errors.New("未回报用量被补成了一个非 nil 的 Usage（不得补零/写假金额）")
	}
	return nil
}
