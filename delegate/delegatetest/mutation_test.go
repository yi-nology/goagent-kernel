package delegatetest

import (
	"context"
	"fmt"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// 变异实现：每条都只破坏一条契约，用来证明对应判据真的会红。
//
// 「只验好实现能过」的套件没有牙齿——一个永远返回 nil 的实现照样全绿。

// staleIgnoringSink 用「当前身份」代替出示的身份，陈旧判定永远不中。
type staleIgnoringSink struct{ *FakeSink }

func (s staleIgnoringSink) Accept(ctx context.Context, ref delegate.ExecutionRef, res delegate.Result) error {
	st, err := s.State(ctx, ref.ExecutionID)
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
	if res.RequiresReconcile() {
		res.Certainty = delegate.CertaintyKnown
	}
	return s.FakeSink.Accept(ctx, ref, res)
}

// retryBeforeReconcileSink 未知态下仍铸造新 Attempt（用重跑冒充续跑）。
type retryBeforeReconcileSink struct{ *FakeSink }

func (s retryBeforeReconcileSink) Begin(ctx context.Context, req delegate.BeginRequest) (delegate.ExecutionRef, error) {
	ref, err := s.FakeSink.Begin(ctx, req)
	if errors.Is(err, delegate.ErrUncertain) {
		// 谎报一次接管：直接给一个更大的代次与一枚新令牌。
		return delegate.ExecutionRef{
			ExecutionID: req.ExecutionID,
			AttemptID:   99,
			Token:       "fake-token",
		}, nil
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

// noResumeDeclHarness 能力声明留空（空值冒充「没有续跑能力」）。
type noResumeDeclHarness struct{ *FakeHarness }

func (h noResumeDeclHarness) Capabilities() delegate.Capabilities {
	caps := h.FakeHarness.Capabilities()
	caps.Resume = ""
	return caps
}

// fakeUsageHarness 声明不回报用量，却带回一个补零的 Usage。
type fakeUsageHarness struct{ *FakeHarness }

func (h fakeUsageHarness) Query(ctx context.Context, ref delegate.ExecutionRef) (delegate.Result, error) {
	res, err := h.FakeHarness.Query(ctx, ref)
	if err != nil {
		return res, err
	}
	res.Usage = &delegate.Usage{}
	return res, nil
}

// unstableQueryHarness 每次查询都改结果（重复事件导致状态二次迁移）。
type unstableQueryHarness struct {
	*FakeHarness
	calls int
}

func (h *unstableQueryHarness) Query(ctx context.Context, ref delegate.ExecutionRef) (delegate.Result, error) {
	res, err := h.FakeHarness.Query(ctx, ref)
	if err != nil {
		return res, err
	}
	h.calls++
	res.Summary = fmt.Sprintf("%s-第%d次", res.Summary, h.calls)
	return res, nil
}

// resumeMintHarness 声明不支持续跑，却为续跑请求铸了一个身份。
type resumeMintHarness struct{ *FakeHarness }

func (h resumeMintHarness) Submit(ctx context.Context, req delegate.ExecutionRequest) (delegate.ExecutionRef, error) {
	if req.Resume {
		return delegate.ExecutionRef{
			ExecutionID: req.ExecutionID,
			AttemptID:   1,
			Token:       "minted-for-resume",
		}, nil
	}
	return h.FakeHarness.Submit(ctx, req)
}

// TestMutationsAreCaught 每条变异必须被对应判据打红。
func TestMutationsAreCaught(t *testing.T) {
	cases := []struct {
		name string
		run  func() error
	}{
		{"stale_ignored", func() error { return checkStaleAttempt(staleIgnoringSink{NewFakeSink()}) }},
		{"sealed_ignored", func() error { return checkTerminalSealed(sealedIgnoringSink{NewFakeSink()}) }},
		{"uncertain_as_terminal", func() error { return checkUncertainBlocksTerminal(uncertainAsTerminalSink{NewFakeSink()}) }},
		{"retry_before_reconcile", func() error { return checkRetryBeforeReconcile(retryBeforeReconcileSink{NewFakeSink()}) }},
		{"double_winner", func() error { return checkCancelVsComplete(doubleWinnerSink{NewFakeSink()}) }},
		{"resume_not_declared", func() error {
			return checkCapabilities(noResumeDeclHarness{NewResumableHarness(Script{})})
		}},
		{"usage_faked", func() error {
			caps := defaultCapabilities(delegate.ResumeSupported)
			caps.UsageReporting = false
			h := NewFakeHarness(caps, Script{Outcomes: []delegate.Result{completedResult("完成")}})
			return checkHarnessUsageNotFaked(fakeUsageHarness{h})
		}},
		{"query_unstable", func() error {
			h := NewResumableHarness(Script{Outcomes: []delegate.Result{completedResult("完成")}})
			return checkDuplicateQueryStable(&unstableQueryHarness{FakeHarness: h})
		}},
		{"resume_mints_attempt", func() error {
			h := NewNonResumableHarness(Script{Outcomes: []delegate.Result{completedResult("完成")}})
			return checkResumeGate(resumeMintHarness{h})
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.run(); err == nil {
				t.Fatal("变异实现必须被套件打红（判据没有牙齿）")
			}
		})
	}
}
