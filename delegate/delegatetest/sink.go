package delegatetest

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// SinkFactory 构造被测的终态接纳面（宿主用 taskboard / commitgate / sideeffect 装配）。
type SinkFactory func(t *testing.T) delegate.Sink

// FakeSink delegate.Sink 的**测试替身**（单进程内存实现）。
//
// 它只证明契约可满足，**不提供跨进程原子性**——不得当生产存储。
// 生产实现要用 taskboard / commitgate 在存储侧做一次原子判定
// （与 sidetest 的分工同一条纪律：套件给判据，不给能上生产的实现）。
type FakeSink struct {
	mu     sync.Mutex
	execs  map[delegate.ExecutionID]*fakeExec
	tokens uint64
}

type fakeExec struct {
	ref       delegate.ExecutionRef
	terminal  *delegate.Result
	uncertain bool
}

// NewFakeSink 创建一份单进程的内存 Sink（每次测试新建一份）。
func NewFakeSink() *FakeSink {
	return &FakeSink{execs: map[delegate.ExecutionID]*fakeExec{}}
}

var _ delegate.Sink = (*FakeSink)(nil)

// Begin 登记一次尝试并铸造身份（AttemptID / Token 单调递增）。
func (s *FakeSink) Begin(ctx context.Context, executionID delegate.ExecutionID) (delegate.ExecutionRef, error) {
	if err := ctx.Err(); err != nil {
		return delegate.ExecutionRef{}, err
	}
	if executionID == "" {
		return delegate.ExecutionRef{}, errors.New("delegatetest: Begin 缺 ExecutionID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.execs[executionID]
	if st == nil {
		st = &fakeExec{}
		s.execs[executionID] = st
	}
	if st.terminal != nil {
		return delegate.ExecutionRef{}, delegate.ErrSealed
	}
	if st.uncertain {
		// 未知态禁止换代重试：必须先对账（否则就是拿重跑冒充续跑）。
		return delegate.ExecutionRef{}, delegate.ErrUncertain
	}
	st.ref.Attempt++
	s.tokens++
	st.ref.Execution = executionID
	st.ref.Token = fmt.Sprintf("tok-%d", s.tokens)
	return st.ref, nil
}

// Accept 以当前 Attempt 身份提交结果。
func (s *FakeSink) Accept(ctx context.Context, ref delegate.ExecutionRef, res delegate.Result) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ref.Validate(); err != nil {
		return err
	}
	if err := res.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.exec(ref.Execution)
	if err != nil {
		return err
	}
	if err := delegate.CheckAttempt(st.ref, ref); err != nil {
		return err
	}
	if st.terminal != nil {
		return delegate.ErrSealed
	}
	if st.uncertain {
		return delegate.ErrUncertain
	}
	if res.Certainty == delegate.CertaintyUncertain {
		st.uncertain = true
		return delegate.ErrUncertain
	}
	stored := cloneResult(res)
	st.terminal = &stored
	return nil
}

// Cancel 取消一次执行（与 Accept 竞争终态）。
func (s *FakeSink) Cancel(ctx context.Context, ref delegate.ExecutionRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ref.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.exec(ref.Execution)
	if err != nil {
		return err
	}
	if err := delegate.CheckAttempt(st.ref, ref); err != nil {
		return err
	}
	if st.terminal != nil {
		return delegate.ErrSealed
	}
	if st.uncertain {
		return delegate.ErrUncertain
	}
	stored := delegate.Result{
		Lifecycle:    delegate.LifecycleCancelled,
		Completeness: delegate.CompletenessFull,
		Certainty:    delegate.CertaintyKnown,
		Reason:       "已取消",
	}
	st.terminal = &stored
	return nil
}

// Reconcile 对账：命中落终态，未命中保持未知。
func (s *FakeSink) Reconcile(ctx context.Context, ref delegate.ExecutionRef, res delegate.Result) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ref.Validate(); err != nil {
		return err
	}
	if err := res.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.exec(ref.Execution)
	if err != nil {
		return err
	}
	if err := delegate.CheckAttempt(st.ref, ref); err != nil {
		return err
	}
	if st.terminal != nil {
		return delegate.ErrSealed
	}
	if res.Certainty == delegate.CertaintyUncertain {
		st.uncertain = true
		return delegate.ErrUncertain
	}
	stored := cloneResult(res)
	st.terminal = &stored
	st.uncertain = false
	return nil
}

// State 读当前状态（终态与未知态）。
func (s *FakeSink) State(ctx context.Context, executionID delegate.ExecutionID) (delegate.State, error) {
	if err := ctx.Err(); err != nil {
		return delegate.State{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.exec(executionID)
	if err != nil {
		return delegate.State{}, err
	}
	out := delegate.State{Ref: st.ref, Uncertain: st.uncertain}
	if st.terminal != nil {
		terminal := cloneResult(*st.terminal)
		out.Terminal = &terminal
	}
	return out, nil
}

// exec 取执行状态；未登记返回 ErrNotFound（不返回零值状态）。
func (s *FakeSink) exec(id delegate.ExecutionID) (*fakeExec, error) {
	st := s.execs[id]
	if st == nil {
		return nil, errors.Wrap(delegate.ErrNotFound, "delegatetest: 执行 "+string(id)+" 没有 Begin 过")
	}
	return st, nil
}

// cloneResult 复制一份结果（切片深拷）。
func cloneResult(res delegate.Result) delegate.Result {
	if res.Missing != nil {
		res.Missing = append([]string(nil), res.Missing...)
	}
	if res.Artifacts != nil {
		res.Artifacts = append([]string(nil), res.Artifacts...)
	}
	return res
}
