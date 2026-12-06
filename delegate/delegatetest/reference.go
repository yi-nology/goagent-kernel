package delegatetest

import (
	"context"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// Reference 参考执行体：套件自测与宿主对照用。
//
// 两种形态由 NewReferenceFactory 选择：
//   - resumable=true：声明 same_session，并提供 session_resume 能力；
//   - resumable=false：显式声明 unsupported，且不提供 session_resume。
type Reference struct {
	policy   delegate.ResumePolicy
	scenario Scenario
	ran      bool
}

// NewReferenceFactory 返回参考执行体的 Factory。
func NewReferenceFactory(resumable bool) Factory {
	policy := delegate.ResumeUnsupported
	if resumable {
		policy = delegate.ResumeSameSession
	}
	return func(scenario Scenario) Fixture {
		ref := &Reference{policy: policy, scenario: scenario}
		return Fixture{Executor: ref, Ran: func() bool { return ref.ran }}
	}
}

// Offer 实现 delegate.Executor。
func (r *Reference) Offer() delegate.Offer {
	provides := []delegate.Capability{CapStructuredOutput}
	if r.policy != delegate.ResumeUnsupported {
		provides = append(provides, CapSessionResume)
	}
	return delegate.Offer{Name: "delegatetest-reference", Provides: provides}
}

// ResumePolicy 实现 delegate.Executor。
func (r *Reference) ResumePolicy() delegate.ResumePolicy { return r.policy }

// Start 实现 delegate.Executor。
func (r *Reference) Start(_ context.Context, _ delegate.ExecutionRef, req delegate.Request) (delegate.Receipt, delegate.Result, error) {
	if err := r.Offer().Accept(req); err != nil {
		return delegate.Receipt{}, delegate.Result{}, err
	}
	switch r.scenario {
	case ScenarioCompleted:
		r.ran = true
		return delegate.Receipt{Status: delegate.StatusCompleted, Summary: "参考执行体完成"},
			delegate.Result{
				Lifecycle:    delegate.LifecycleCompleted,
				Completeness: delegate.CompletenessFull,
				Certainty:    delegate.CertaintyKnown,
			}, nil
	case ScenarioRefused:
		r.ran = true
		reason := "参考执行体按脚本拒绝"
		return delegate.Receipt{Status: delegate.StatusRefused, Failure: reason},
			delegate.Result{
				Lifecycle:    delegate.LifecycleRejected,
				Completeness: delegate.CompletenessFull,
				Certainty:    delegate.CertaintyKnown,
				Reason:       reason,
			}, nil
	case ScenarioFailed:
		r.ran = true
		reason := "参考执行体按脚本失败"
		return delegate.Receipt{Status: delegate.StatusFailed, Failure: reason},
			delegate.Result{
				Lifecycle:    delegate.LifecycleFailed,
				Completeness: delegate.CompletenessFull,
				Certainty:    delegate.CertaintyKnown,
				Reason:       reason,
			}, nil
	case ScenarioPartial:
		r.ran = true
		return delegate.Receipt{Status: delegate.StatusCompleted, Summary: "参考执行体完成了一部分"},
			delegate.Result{
				Lifecycle:    delegate.LifecycleCompleted,
				Completeness: delegate.CompletenessPartial,
				Certainty:    delegate.CertaintyKnown,
				Missing:      []string{"未覆盖的范围"},
			}, nil
	case ScenarioTimeout:
		r.ran = true
		reason := "参考执行体按脚本超时"
		return delegate.Receipt{Status: delegate.StatusFailed, Failure: reason},
			delegate.Result{
				Lifecycle:    delegate.LifecycleTimeout,
				Completeness: delegate.CompletenessPartial,
				Certainty:    delegate.CertaintyKnown,
				Missing:      []string{"超时前未跑完的范围"},
				Reason:       reason,
			}, nil
	case ScenarioNoUsage:
		r.ran = true
		return delegate.Receipt{Status: delegate.StatusCompleted, Summary: "参考执行体完成（未回报用量）"},
			delegate.Result{
				Lifecycle:      delegate.LifecycleCompleted,
				Completeness:   delegate.CompletenessFull,
				Certainty:      delegate.CertaintyKnown,
				UsageReporting: false,
			}, nil
	default:
		return delegate.Receipt{}, delegate.Result{},
			errors.Wrap(delegate.ErrUnsupported, "delegatetest: 参考执行体没有该场景的脚本")
	}
}

// Cancel 实现 delegate.Executor。
func (r *Reference) Cancel(context.Context, delegate.ExecutionRef) error { return nil }
