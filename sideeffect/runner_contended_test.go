// runner_contended_test.go —— Runner.Run 的 contended 出口哨兵化
// （issue #699：唯一不可重试类别反而是包内唯一没有哨兵的错误）。
package sideeffect

import (
	"context"
	"testing"
	"time"

	"github.com/oekit/pkg/errors"
)

// TestRunContendedIsErrContended 钉住 Runner.Run 在 contended 结论上返回的
// 错误必须可 errors.Is 判为 ErrContended。
//
// 为什么这条要有：Run 是给「不需要区分判据」的调用方的便捷面，但失败时
// 唯一需要区别对待的类别恰恰是 contended——它表示「动作确定未施加、可以
// 退避重试」，与其余真失败语义完全不同。此前这条出口每次调用现造一个新
// 错误值（errors.New），调用方只能匹配中文文案：文案即协议，一改即静默
// 失效，且改文案的人不会知道有人在匹配它。
func TestRunContendedIsErrContended(t *testing.T) {
	st := newFakeStore()
	r := NewRunner(st, 30*time.Second)
	ctx := context.Background()
	a := act("k1", "res-a")

	// 手动占住资源（模拟他人活持有，未过期）。
	st.mu.Lock()
	st.holders["res-a"] = fakeHold{
		lease:   Lease{Resource: "res-a", Fence: 1, TTL: 30 * time.Second},
		expires: st.now.Add(30 * time.Second),
	}
	st.mu.Unlock()

	calls := 0
	_, err := r.Run(ctx, a, func(context.Context, Lease) (Result, error) {
		calls++
		return Result{Payload: []byte("x")}, nil
	})
	if err == nil {
		t.Fatal("资源被他人持有时 Run 必须返回错误（Run 把 contended 降级成 error）")
	}
	if !errors.Is(err, ErrContended) {
		t.Fatalf("contended 错误必须可 errors.Is 判为 ErrContended，实得 %v", err)
	}
	if calls != 0 {
		t.Fatalf("被占用时不该调用动作体，实得 %d 次", calls)
	}
}

// TestRunContendedErrorIsNotOtherSentinel 钉住 contended 错误**只**是
// ErrContended：不得与包内其它哨兵混淆。
//
// 这一条是上一条的对面：errors.Is 判据的价值在于**分流**——把 contended
// 错认成 ErrUnknownOutcome（真失败）会让宿主放弃重试，把动作永久丢弃。
// 故此处显式断言它不匹配任何一个其它哨兵。
func TestRunContendedErrorIsNotOtherSentinel(t *testing.T) {
	st := newFakeStore()
	r := NewRunner(st, 30*time.Second)
	ctx := context.Background()
	a := act("k1", "res-a")

	st.mu.Lock()
	st.holders["res-a"] = fakeHold{
		lease:   Lease{Resource: "res-a", Fence: 1, TTL: 30 * time.Second},
		expires: st.now.Add(30 * time.Second),
	}
	st.mu.Unlock()

	_, err := r.Run(ctx, a, func(context.Context, Lease) (Result, error) {
		return Result{}, nil
	})
	if err == nil {
		t.Fatal("资源被他人持有时 Run 必须返回错误")
	}
	for _, other := range []error{
		ErrNoStore,
		ErrInvalidAction,
		ErrUnknownOutcome,
		ErrLeaseLost,
		ErrOutcomeUnknown,
		ErrFenceStale,
	} {
		if errors.Is(err, other) {
			t.Fatalf("contended 错误不应匹配其它哨兵 %v（实得 %v）——"+
				"分流判据要能区分「没轮上」与「真失败」", other, err)
		}
	}
}

// TestErrContendedMessageUnchanged 钉住错误文案不变——宿主可能已经在匹配
// 它（issue #699 验收判据：「文案不变」）。
//
// 哨兵化只应换「错误从哪来」，不该换「错误说什么」：文案是既有协议的
// 一部分，改它等于让在匹配文案的宿主静默失效。
func TestErrContendedMessageUnchanged(t *testing.T) {
	if got := ErrContended.Error(); got != "副作用资源正被他人持有" {
		t.Fatalf("contended 错误文案变了：实得 %q，期望 %q", got, "副作用资源正被他人持有")
	}
}
