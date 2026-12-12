package sideeffect

import (
	"context"
	"testing"
	"time"

	"github.com/oekit/pkg/errors"
)

// 本文件钉住**清理失败必须变红**（issue #727）。
//
// Runner 的三条清理出口（准备阶段失败 / 施加前持有资格检查失败 / 施加失败但
// 可安全重试）此前都用 `_ = store.Abandon(...)` 吞掉清理错误：清理失败后
// 执行意图悬置（这个 Key 被卡死：租约未过期时无辜重试被顶回）或被误转未知态
//（要求人工对账，而这次什么都没施加），调用方**无感知**——与同函数里
// MarkUncertain 失败「必须变红」的口径自相矛盾（一条清理出口变绿、一条变红）。
//
// 判据（三条各一）：清理失败的错误必须**并进返回错误链**（errors.Is 判得到），
// 且**原错误身份与 Outcome 不变**（调用方原来怎么判，现在还怎么判）。

// TestAbandonFailureVisibleInPreparePath 准备阶段失败 + 清理失败：两条错误
// 都必须在错误链里。
func TestAbandonFailureVisibleInPreparePath(t *testing.T) {
	st := newFakeStore()
	cleanupErr := errors.New("注入的清理失败")
	st.abandonErr = cleanupErr
	r := NewRunner(st, 30*time.Second)
	ctx := context.Background()

	prepareErr := errors.New("注入的准备失败")
	outcome, _, err := r.ExecuteWith(ctx, act("k1", "res-a"), Effect{
		Prepare: func(context.Context) (any, error) { return nil, prepareErr },
		Apply:   func(context.Context, any, Lease) (Result, error) { return Result{}, nil },
	})
	if outcome != OutcomeContended {
		t.Fatalf("准备失败（未施加任何副作用）应判 contended，实得 %v", outcome)
	}
	if !errors.Is(err, prepareErr) {
		t.Fatalf("原始失败必须仍在错误链里（errors.Is 判得到），实得 %v", err)
	}
	if !errors.Is(err, cleanupErr) {
		t.Fatalf("清理失败必须并进错误链（不得被吞掉），实得 %v", err)
	}
	if st.abandonCalls != 1 {
		t.Fatalf("准备失败后应撤销执行意图 1 次，实得 %d", st.abandonCalls)
	}
}

// TestAbandonFailureVisibleInRenewPath 施加前持有资格检查失败 + 清理失败：
// ErrLeaseLost 的身份不变，清理失败也必须在错误链里。
//
// 现场：Prepare 把时钟推过 TTL ⇒ 租约到期 ⇒ 持有资格检查判「闸已易主」。
func TestAbandonFailureVisibleInRenewPath(t *testing.T) {
	st := newFakeStore()
	cleanupErr := errors.New("注入的清理失败")
	st.abandonErr = cleanupErr
	r := NewRunner(st, 30*time.Second)
	ctx := context.Background()

	outcome, _, err := r.ExecuteWith(ctx, act("k2", "res-b"), Effect{
		Prepare: func(context.Context) (any, error) {
			st.advance(2 * time.Minute) // 推过 TTL ⇒ 租约到期
			return nil, nil
		},
		Apply: func(context.Context, any, Lease) (Result, error) {
			t.Fatal("持有资格检查失败后不得进入施加阶段")
			return Result{}, nil
		},
	})
	if outcome != OutcomeContended {
		t.Fatalf("持有资格检查失败（未施加任何副作用）应判 contended，实得 %v", outcome)
	}
	if !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("闸已易主的身份必须保留（errors.Is(err, ErrLeaseLost)），实得 %v", err)
	}
	if !errors.Is(err, cleanupErr) {
		t.Fatalf("清理失败必须并进错误链（不得被吞掉），实得 %v", err)
	}
	if st.abandonCalls != 1 {
		t.Fatalf("持有资格检查失败后应撤销执行意图 1 次，实得 %d", st.abandonCalls)
	}
}

// TestAbandonFailureVisibleInRetrySafePath 施加失败（声明可安全重试）+ 清理
// 失败：施加失败的原始错误仍在错误链里，清理失败也必须在错误链里。
func TestAbandonFailureVisibleInRetrySafePath(t *testing.T) {
	st := newFakeStore()
	cleanupErr := errors.New("注入的清理失败")
	st.abandonErr = cleanupErr
	r := NewRunner(st, 30*time.Second)
	ctx := context.Background()

	a := act("k3", "res-c")
	a.RetrySafety = RetrySafetySafe
	applyErr := errors.New("注入的施加失败")
	outcome, _, err := r.ExecuteWith(ctx, a, Effect{
		Apply: func(context.Context, any, Lease) (Result, error) { return Result{}, applyErr },
	})
	if outcome != OutcomeContended {
		t.Fatalf("可安全重试的施加失败应判 contended，实得 %v", outcome)
	}
	if !errors.Is(err, applyErr) {
		t.Fatalf("原始失败必须仍在错误链里（errors.Is 判得到），实得 %v", err)
	}
	if !errors.Is(err, cleanupErr) {
		t.Fatalf("清理失败必须并进错误链（不得被吞掉），实得 %v", err)
	}
	if st.abandonCalls != 1 {
		t.Fatalf("可安全重试的施加失败后应撤销执行意图 1 次，实得 %d", st.abandonCalls)
	}
}
