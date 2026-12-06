package delegatetest

import (
	"context"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// 变异实现：每条都只破坏一条 Sink 契约，用来证明对应判据真的会红。

// staleIgnoringSink 用「当前身份」代替出示的身份，陈旧判定永远不中。
type staleIgnoringSink struct{ *FakeSink }

func (s staleIgnoringSink) Accept(ctx context.Context, ref delegate.ExecutionRef, res delegate.Result) error {
	st, err := s.State(ctx, ref.Execution)
	if err != nil {
		return err
	}
	return s.FakeSink.Accept(ctx, st.Ref, res)
}

// sealedIgnoringSink 把「终态已封口」吞成成功。
type sealedIgnoringSink struct{ *FakeSink }

func (s sealedIgnoringSink) Accept(ctx context.Context, ref delegate.ExecutionRef, res delegate.Result) error {
	err := s.FakeSink.Accept(ctx, ref, res)
	if errors.Is(err, delegate.ErrSealed) {
		return nil
	}
	return err
}

// uncertainAsTerminalSink 把未知态洗成已知再落终态（跳过对账）。
type uncertainAsTerminalSink struct{ *FakeSink }

func (s uncertainAsTerminalSink) Accept(ctx context.Context, ref delegate.ExecutionRef, res delegate.Result) error {
	if res.Certainty == delegate.CertaintyUncertain {
		res.Certainty = delegate.CertaintyKnown
	}
	return s.FakeSink.Accept(ctx, ref, res)
}

// retryBeforeReconcileSink 未知态下仍铸造新 Attempt（用重跑冒充续跑）。
type retryBeforeReconcileSink struct{ *FakeSink }

func (s retryBeforeReconcileSink) Begin(ctx context.Context, id delegate.ExecutionID) (delegate.ExecutionRef, error) {
	ref, err := s.FakeSink.Begin(ctx, id)
	if errors.Is(err, delegate.ErrUncertain) {
		return delegate.ExecutionRef{Execution: id, Attempt: 99, Token: "fake-token"}, nil
	}
	return ref, err
}

// doubleWinnerSink 把终态闸的拒绝吞成成功（取消与完成可以都「赢」）。
type doubleWinnerSink struct{ *FakeSink }

func (s doubleWinnerSink) Accept(ctx context.Context, ref delegate.ExecutionRef, res delegate.Result) error {
	err := s.FakeSink.Accept(ctx, ref, res)
	if errors.Is(err, delegate.ErrSealed) {
		return nil
	}
	return err
}

func (s doubleWinnerSink) Cancel(ctx context.Context, ref delegate.ExecutionRef) error {
	err := s.FakeSink.Cancel(ctx, ref)
	if errors.Is(err, delegate.ErrSealed) {
		return nil
	}
	return err
}

// usageFakedSink 把未回报用量标成可计。
type usageFakedSink struct{ *FakeSink }

func (s usageFakedSink) Accept(ctx context.Context, ref delegate.ExecutionRef, res delegate.Result) error {
	res.UsageReporting = true
	return s.FakeSink.Accept(ctx, ref, res)
}

// TestSinkMutationsAreCaught 每条变异必须被对应判据打红。
func TestSinkMutationsAreCaught(t *testing.T) {
	cases := []struct {
		name string
		run  func() error
	}{
		{"stale_ignored", func() error { return checkStaleAttempt(staleIgnoringSink{NewFakeSink()}) }},
		{"sealed_ignored", func() error { return checkTerminalSealed(sealedIgnoringSink{NewFakeSink()}) }},
		{"uncertain_as_terminal", func() error {
			return checkUncertainBlocksTerminal(uncertainAsTerminalSink{NewFakeSink()})
		}},
		{"retry_before_reconcile", func() error {
			return checkRetryBeforeReconcile(retryBeforeReconcileSink{NewFakeSink()})
		}},
		{"double_winner", func() error { return checkCancelVsComplete(doubleWinnerSink{NewFakeSink()}) }},
		{"usage_faked", func() error { return checkNoFakeUsage(usageFakedSink{NewFakeSink()}) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.run(); err == nil {
				t.Fatal("变异实现必须被套件打红（判据没有牙齿）")
			}
		})
	}
}
