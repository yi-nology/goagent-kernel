package delegatetest

import (
	"context"
	"fmt"

	"github.com/oekit/concurrency/async"
	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

func checkUncertainBlocksTerminal(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, "uncertain-state-case")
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
	if err := s.Accept(ctx, ref, completedResult()); !errors.Is(err, delegate.ErrUncertain) {
		return fmt.Errorf("未知态下提交已知结果必须仍报 ErrUncertain（对账前不许猜），实得 %v", err)
	}
	st, _ = s.State(ctx, "uncertain-state-case")
	if st.Terminal != nil {
		return errors.New("未知态下直接落了终态（跳过了对账）")
	}
	return nil
}

// checkRetryBeforeReconcile 未知态下换代重试（Begin）必须被拒；对账命中后
// 执行已终局，Begin 报 ErrSealed（不是 ErrUncertain，也不是成功）。
func checkRetryBeforeReconcile(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, "retry-before-reconcile")
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, uncertainResult()); !errors.Is(err, delegate.ErrUncertain) {
		return fmt.Errorf("准备未知态失败: %v", err)
	}
	if _, err := s.Begin(ctx, "retry-before-reconcile"); !errors.Is(err, delegate.ErrUncertain) {
		return fmt.Errorf("对账前换代重试必须报 ErrUncertain，实得 %v", err)
	}
	if err := s.Reconcile(ctx, ref, completedResult()); err != nil {
		return fmt.Errorf("对账命中必须落终态: %w", err)
	}
	if _, err := s.Begin(ctx, "retry-before-reconcile"); !errors.Is(err, delegate.ErrSealed) {
		return fmt.Errorf("对账命中后 Begin 必须报 ErrSealed（执行已终局），实得 %v", err)
	}
	return nil
}

// checkReconcileHit 对账命中落一次终态；二次对账返回 ErrSealed。
func checkReconcileHit(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, "reconcile-hit")
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, uncertainResult()); !errors.Is(err, delegate.ErrUncertain) {
		return err
	}
	if err := s.Reconcile(ctx, ref, completedResult()); err != nil {
		return fmt.Errorf("对账命中必须成功: %w", err)
	}
	st, err := s.State(ctx, "reconcile-hit")
	if err != nil {
		return err
	}
	if st.Terminal == nil || st.Uncertain {
		return errors.New("对账命中没有落终态，或未知态没有清除")
	}
	if err := s.Reconcile(ctx, ref, completedResult()); !errors.Is(err, delegate.ErrSealed) {
		return fmt.Errorf("二次对账必须报 ErrSealed，实得 %v", err)
	}
	return nil
}

// checkReconcileMiss 对账未命中保持未知态：不猜成功、不猜失败、不落终态。
func checkReconcileMiss(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, "reconcile-miss")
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
		ref, err := s.Begin(ctx, id)
		if err != nil {
			return err
		}
		errs := make(chan error, 2)
		async.GoSafeWithErrChannel(errs, func() error { return s.Accept(ctx, ref, completedResult()) })
		async.GoSafeWithErrChannel(errs, func() error { return s.Cancel(ctx, ref) })
		// 每次提交恰好发回一个值（成功 nil / 失败 error / panic 载体），
		// 收满两个即两边都已收场；不 close、不依赖 WaitGroup 时序。
		first, second := <-errs, <-errs
		nils := 0
		for _, err := range []error{first, second} {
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
		if st.Terminal.Lifecycle != delegate.LifecycleCompleted &&
			st.Terminal.Lifecycle != delegate.LifecycleCancelled {
			return fmt.Errorf("%s: 终态只能是完成或取消，实得 %q", id, st.Terminal.Lifecycle)
		}
	}
	return nil
}

// checkRejectedUnsupportedDistinct 拒绝执行与能力缺失必须各自可辨认，
// 且都**不得**是 failed（修法完全不同：改需求 vs 补能力）。
func checkRejectedUnsupportedDistinct(s delegate.Sink) error {
	ctx := context.Background()
	rejRef, err := s.Begin(ctx, "rejected-case")
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, rejRef, delegate.Result{
		Lifecycle:    delegate.LifecycleRejected,
		Completeness: delegate.CompletenessFull,
		Certainty:    delegate.CertaintyKnown,
		Reason:       "超出授权范围",
	}); err != nil {
		return fmt.Errorf("拒绝执行必须可接纳: %w", err)
	}
	unsupRef, err := s.Begin(ctx, "unsupported-case")
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, unsupRef, delegate.Result{
		Lifecycle:    delegate.LifecycleUnsupported,
		Completeness: delegate.CompletenessFull,
		Certainty:    delegate.CertaintyKnown,
		Reason:       "不提供结构化输出",
	}); err != nil {
		return fmt.Errorf("能力缺失必须可接纳: %w", err)
	}
	rej, _ := s.State(ctx, "rejected-case")
	unsup, _ := s.State(ctx, "unsupported-case")
	if rej.Terminal == nil || unsup.Terminal == nil {
		return errors.New("拒绝/缺失没有落终态")
	}
	if rej.Terminal.Lifecycle != delegate.LifecycleRejected {
		return fmt.Errorf("拒绝落成了 %q，期望 rejected", rej.Terminal.Lifecycle)
	}
	if unsup.Terminal.Lifecycle != delegate.LifecycleUnsupported {
		return fmt.Errorf("能力缺失落成了 %q，期望 unsupported", unsup.Terminal.Lifecycle)
	}
	if rej.Terminal.Lifecycle == delegate.LifecycleFailed ||
		unsup.Terminal.Lifecycle == delegate.LifecycleFailed {
		return errors.New("拒绝执行或能力缺失被落成了 failed")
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

// checkNoFakeUsage 外部未回报用量时，终态的 UsageReporting 必须仍是 false——
// 把它翻成 true 等于伪造「用量可计」。
func checkNoFakeUsage(s delegate.Sink) error {
	ctx := context.Background()
	ref, err := s.Begin(ctx, "no-usage")
	if err != nil {
		return err
	}
	if err := s.Accept(ctx, ref, completedResult()); err != nil {
		return err
	}
	st, err := s.State(ctx, "no-usage")
	if err != nil {
		return err
	}
	if st.Terminal == nil {
		return errors.New("没有终态")
	}
	if st.Terminal.UsageReporting {
		return errors.New("未回报用量被标成了 UsageReporting=true")
	}
	return nil
}
