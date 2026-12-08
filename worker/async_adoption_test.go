// async_adoption_test.go —— 深度采用 oekit/concurrency/async 新能力的契约验证：
//  1. invokeHandler 经 async.RunSafeCtxRet 透传 ctx 到全局 PanicHandler 并保留 *async.PanicError 与原 error 身份；
//  2. notifyLeaseLost 经 async.RunSafeLabeled 携带结构化任务标签 worker.OnLeaseLost；
//  3. executeOne 收场经 async.DetachedContext 触发全局 ContextEnricher 并解耦取消信号。
package worker

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oekit/concurrency/async"
	"github.com/oekit/pkg/errors"
	"github.com/oekit/pkg/errors/panictest"

	"github.com/yi-nology/goagent-kernel/taskboard"
)

type traceCtxKey struct{}

func TestInvokeHandlerRunSafeCtxRetPreservesContextAndPanicError(t *testing.T) {
	prev := async.GlobalPanicHandler()
	var gotTrace atomic.Value
	async.SetPanicHandler(func(ctx context.Context, _ any, _ []byte) {
		if v, ok := ctx.Value(traceCtxKey{}).(string); ok {
			gotTrace.Store(v)
		}
	})
	defer async.SetPanicHandler(prev)

	sentinel := errors.New("boom-sentinel")
	loop := &Loop{
		handler: HandlerFunc(func(context.Context, taskboard.Task) error {
			panic(sentinel)
		}),
	}
	ctx := context.WithValue(context.Background(), traceCtxKey{}, "trace-42")
	err := loop.invokeHandler(ctx, taskboard.Task{ID: "t1"})
	if err == nil {
		t.Fatal("handler panic 必须被收敛为 error")
	}
	var pe *async.PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("panic 收编必须保留 *async.PanicError 载体，got %v", err)
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("panic(error) 的原始错误身份必须经 Unwrap 保留，got %v", err)
	}
	if v, _ := gotTrace.Load().(string); v != "trace-42" {
		t.Fatalf("全局 PanicHandler 必须收到调用方 ctx 携带的 trace 值，got %q", v)
	}
}

func TestNotifyLeaseLostCarriesStructuredTaskLabel(t *testing.T) {
	prev := async.GlobalPanicHandler()
	var gotTask atomic.Value
	async.SetPanicHandler(func(ctx context.Context, _ any, _ []byte) {
		gotTask.Store(async.TaskFromContext(ctx))
	})
	defer async.SetPanicHandler(prev)

	loop := &Loop{
		cfg: Config{
			OnLeaseLost: func(taskboard.TaskID, LeaseLostCause) {
				panic("hook boom")
			},
		},
	}
	loop.notifyLeaseLost("t1", LeaseLostTakenOver)
	if v, _ := gotTask.Load().(string); v != "worker.OnLeaseLost" {
		t.Fatalf("notifyLeaseLost panic 必须携带结构化任务标签 worker.OnLeaseLost，got %q", v)
	}
}

type enrichCheckBoard struct {
	*testBoardWrap
	completeTrace atomic.Value
}

type testBoardWrap struct {
	taskboard.RenewingBoard
}

func (b *enrichCheckBoard) Complete(ctx context.Context, id taskboard.TaskID, token string) error {
	if v, ok := ctx.Value(traceCtxKey{}).(string); ok {
		b.completeTrace.Store(v)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return b.RenewingBoard.Complete(ctx, id, token)
}

func TestExecuteOneFinalizationUsesAsyncDetachedContextEnricher(t *testing.T) {
	async.SetContextEnricher(func(parent, bg context.Context) context.Context {
		if v, ok := parent.Value(traceCtxKey{}).(string); ok {
			return context.WithValue(bg, traceCtxKey{}, "enriched:"+v)
		}
		return bg
	})
	defer async.SetContextEnricher(nil)

	clock := newTestClock()
	inner := newTestBoard(clock)
	inner.Seed(taskboard.Task{ID: "t1", State: taskboard.StateOpen})
	board := &enrichCheckBoard{testBoardWrap: &testBoardWrap{RenewingBoard: inner}}

	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), traceCtxKey{}, "req-99"))
	task, err := inner.Claim(ctx, "t1", "w-1", taskboard.ClaimRequest{TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}

	loop := &Loop{
		board: board,
		handler: HandlerFunc(func(context.Context, taskboard.Task) error {
			cancel() // 模拟执行完瞬间外层停机取消
			return nil
		}),
		cfg: Config{TTL: time.Minute, RenewMargin: 20 * time.Second},
	}
	if err := loop.executeOne(ctx, newInflight(), task); err != nil {
		t.Fatalf("外层取消后收场应经 DetachedContext 成功落地，got %v", err)
	}
	if got, _ := board.completeTrace.Load().(string); got != "enriched:req-99" {
		t.Fatalf("收场 ctx 应经 async.DetachedContext 触发全局 ContextEnricher，got %q", got)
	}
}

type panicValBatchBoard struct {
	taskboard.RenewingBoard
	val any
}

func (b panicValBatchBoard) RenewBatch(context.Context, []taskboard.RenewRequest) ([]taskboard.Renewal, error) {
	panic(b.val)
}

func TestWorkerPanicPathsConformToOekitPanicTest(t *testing.T) {
	prev := async.GlobalPanicHandler()
	async.SetPanicHandler(func(context.Context, any, []byte) {})
	defer async.SetPanicHandler(prev)

	panictest.Run(t, panictest.Checks{
		Name: "worker.async.PanicError",
		Captures: []panictest.Capture{
			{
				Name: "invokeHandler",
				Do: func(value any) error {
					loop := &Loop{handler: HandlerFunc(func(context.Context, taskboard.Task) error { panic(value) })}
					return loop.invokeHandler(context.Background(), taskboard.Task{ID: "t1"})
				},
			},
			{
				Name: "renewBatchCall",
				Do: func(value any) error {
					loop := &Loop{}
					_, err := loop.renewBatchCall(context.Background(), panicValBatchBoard{val: value}, nil)
					return err
				},
			},
		},
		Value: func(err error) any {
			var pe *async.PanicError
			if errors.As(err, &pe) {
				return pe.Value
			}
			return nil
		},
		Stack: func(err error) string {
			var pe *async.PanicError
			if errors.As(err, &pe) {
				return string(pe.Stack)
			}
			return ""
		},
		As: func(err error) bool {
			var pe *async.PanicError
			return errors.As(err, &pe)
		},
	})
}

func (b *enrichCheckBoard) Release(ctx context.Context, id taskboard.TaskID, token string) error {
	if v, ok := ctx.Value(traceCtxKey{}).(string); ok {
		b.completeTrace.Store(v)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return b.RenewingBoard.Release(ctx, id, token)
}

func TestManagedReleaseUsesAsyncDetachedContextEnricher(t *testing.T) {
	async.SetContextEnricher(func(parent, bg context.Context) context.Context {
		if v, ok := parent.Value(traceCtxKey{}).(string); ok {
			return context.WithValue(bg, traceCtxKey{}, "enriched:"+v)
		}
		return bg
	})
	defer async.SetContextEnricher(nil)

	clock := newTestClock()
	inner := newTestBoard(clock)
	inner.Seed(taskboard.Task{ID: "t1", State: taskboard.StateOpen})
	board := &enrichCheckBoard{testBoardWrap: &testBoardWrap{RenewingBoard: inner}}

	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), traceCtxKey{}, "rel-77"))
	task, err := inner.Claim(ctx, "t1", "w-1", taskboard.ClaimRequest{TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	cancel()

	exec := &ManagedExecutor{board: board}
	if err := exec.release(ctx, task.ID, task.Lease.Token); err != nil {
		t.Fatalf("外层取消后 release 应经 DetachedContext 成功归还租约，got %v", err)
	}
	if got, _ := board.completeTrace.Load().(string); got != "enriched:rel-77" {
		t.Fatalf("release ctx 应经 async.DetachedContext 触发全局 ContextEnricher，got %q", got)
	}
}
