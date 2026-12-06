package delegatetest

import (
	"context"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

func TestReferenceResumable(t *testing.T) {
	Run(t, NewReferenceFactory(true))
}

func TestReferenceOneShot(t *testing.T) {
	Run(t, NewReferenceFactory(false))
}

// 以下用例验证套件**有牙齿**：坏实现必须被逐条判红，而不是「看起来绿」。
// 判据走 check* 纯函数，不依赖 testing.T 的失败捕获。

func TestSuiteCatchesPartialAsComplete(t *testing.T) {
	fx := Fixture{
		Executor: &stub{
			offer:  delegate.Offer{Name: "bad", Provides: []delegate.Capability{CapStructuredOutput}},
			policy: delegate.ResumeUnsupported,
			start: func() (delegate.Receipt, delegate.Result, error) {
				return delegate.Receipt{Status: delegate.StatusCompleted, Summary: "done"},
					delegate.Result{
						Lifecycle:    delegate.LifecycleCompleted,
						Completeness: delegate.CompletenessPartial,
						Certainty:    delegate.CertaintyKnown,
					}, nil
			},
		},
		Ran: func() bool { return true },
	}
	if err := checkNormalCompletion(fx); err == nil {
		t.Fatal("部分完成且无缺失面被当成完整成功放行")
	}
}

func TestSuiteCatchesRefusalAsFailure(t *testing.T) {
	fx := Fixture{
		Executor: &stub{
			offer:  delegate.Offer{Name: "bad", Provides: []delegate.Capability{CapStructuredOutput}},
			policy: delegate.ResumeUnsupported,
			start: func() (delegate.Receipt, delegate.Result, error) {
				return delegate.Receipt{Status: delegate.StatusFailed, Failure: "boom"},
					delegate.Result{
						Lifecycle:    delegate.LifecycleFailed,
						Completeness: delegate.CompletenessFull,
						Certainty:    delegate.CertaintyKnown,
						Reason:       "boom",
					}, nil
			},
		},
		Ran: func() bool { return true },
	}
	if err := checkRefusalIsNotFailure(fx); err == nil {
		t.Fatal("拒绝被混进失败（两种修法完全不同）却未判红")
	}
}

func TestSuiteCatchesUnsupportedThatRan(t *testing.T) {
	fx := Fixture{
		Executor: &stub{
			offer:  delegate.Offer{Name: "bad", Provides: []delegate.Capability{CapStructuredOutput}},
			policy: delegate.ResumeUnsupported,
			start: func() (delegate.Receipt, delegate.Result, error) {
				return delegate.Receipt{}, delegate.Result{},
					errors.Wrap(delegate.ErrUnsupported, "bad implementation")
			},
		},
		Ran: func() bool { return true },
	}
	if err := checkUnsupportedNeverRuns(fx); err == nil {
		t.Fatal("能力缺失仍执行了动作，套件未判红")
	}
}

func TestSuiteCatchesResumeDeclarationDrift(t *testing.T) {
	fx := Fixture{
		Executor: &stub{
			offer:  delegate.Offer{Name: "bad", Provides: []delegate.Capability{CapStructuredOutput}},
			policy: delegate.ResumeSameSession,
			start: func() (delegate.Receipt, delegate.Result, error) {
				return delegate.Receipt{}, delegate.Result{}, nil
			},
		},
		Ran: func() bool { return false },
	}
	if err := checkResumeDeclaration(fx); err == nil {
		t.Fatal("声明 same_session 却不提供 session_resume 能力，套件未判红")
	}
}

func TestSuiteRejectsMissingObservation(t *testing.T) {
	fx := Fixture{Executor: &stub{
		offer:  delegate.Offer{Name: "bad", Provides: []delegate.Capability{CapStructuredOutput}},
		policy: delegate.ResumeUnsupported,
	}}
	if err := checkNormalCompletion(fx); err == nil {
		t.Fatal("没有 Ran 观测面的 Fixture 被放行")
	}
	if err := validateFixture(Fixture{}); err == nil {
		t.Fatal("空 Fixture 被放行")
	}
}

func TestReferenceCancel(t *testing.T) {
	fx := NewReferenceFactory(true)(ScenarioCompleted)
	if err := fx.Executor.Cancel(context.Background(), validRef()); err != nil {
		t.Fatalf("参考执行体取消失败：%v", err)
	}
}

func TestReferenceUnknownScenario(t *testing.T) {
	fx := NewReferenceFactory(false)(Scenario("bogus"))
	receipt, result, err := fx.Executor.Start(context.Background(), validRef(), normalRequest())
	if !errors.Is(err, delegate.ErrUnsupported) {
		t.Fatalf("未知场景应返回 ErrUnsupported，得到 %v", err)
	}
	if receipt.Status != "" || result.Lifecycle != "" {
		t.Fatal("未知场景不应产出回执或结果")
	}
	if fx.Ran() {
		t.Fatal("未知场景不应被标记为已执行")
	}
}

// stub 可编程执行体：只用于验证套件判据，不参与参考实现。
type stub struct {
	offer  delegate.Offer
	policy delegate.ResumePolicy
	start  func() (delegate.Receipt, delegate.Result, error)
}

func (s *stub) Offer() delegate.Offer { return s.offer }

func (s *stub) ResumePolicy() delegate.ResumePolicy { return s.policy }

func (s *stub) Start(context.Context, delegate.ExecutionRef, delegate.Request) (delegate.Receipt, delegate.Result, error) {
	return s.start()
}

func (s *stub) Cancel(context.Context, delegate.ExecutionRef) error { return nil }
