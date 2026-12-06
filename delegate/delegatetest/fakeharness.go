package delegatetest

import (
	"context"
	"fmt"
	"sync"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// Script 一类 Fake Harness 的行为脚本。
type Script struct {
	// Outcomes Query 依次返回的结果（最后一项会被重复返回，模拟终态稳定）。
	Outcomes []delegate.Result
	// Reconcile 对账结果；nil = 对账未命中（返回 Certainty=Uncertain）。
	Reconcile *delegate.Result
}

// FakeHarness 外部执行体的**测试替身**（两类：可恢复 / 不可恢复）。
//
// 它按脚本返回结果，不执行任何真实子进程、不携带领域词。用途：
//
//   - 宿主在自己的测试里演练 15 个场景；
//   - 作为 `RunHarness` 的参考实现，证明套件可满足；
//   - 作为「坏实现会红」变异测试的基座。
type FakeHarness struct {
	mu        sync.Mutex
	caps      delegate.Capabilities
	script    Script
	refs      map[delegate.ExecutionID]delegate.ExecutionRef
	attempts  map[delegate.ExecutionID]delegate.AttemptID
	queries   map[delegate.ExecutionID]int
	cancelled map[delegate.ExecutionID]bool
	tokens    uint64
}

var _ Harness = (*FakeHarness)(nil)

// NewResumableHarness 创建声明「支持续跑 + 回报用量」的 Fake。
func NewResumableHarness(script Script) *FakeHarness {
	return NewFakeHarness(defaultCapabilities(delegate.ResumeSupported), script)
}

// NewNonResumableHarness 创建声明「不支持续跑」的 Fake（Resume 显式
// Unsupported——不支持也必须声明，不许留空）。
func NewNonResumableHarness(script Script) *FakeHarness {
	return NewFakeHarness(defaultCapabilities(delegate.ResumeUnsupported), script)
}

// NewFakeHarness 按给定的能力声明创建 Fake（用于演练不回报用量的形态）。
func NewFakeHarness(caps delegate.Capabilities, script Script) *FakeHarness {
	return &FakeHarness{
		caps:      caps,
		script:    script,
		refs:      map[delegate.ExecutionID]delegate.ExecutionRef{},
		attempts:  map[delegate.ExecutionID]delegate.AttemptID{},
		queries:   map[delegate.ExecutionID]int{},
		cancelled: map[delegate.ExecutionID]bool{},
	}
}

// defaultCapabilities 两类 Fake 的公共能力声明。
func defaultCapabilities(resume delegate.ResumePolicy) delegate.Capabilities {
	return delegate.Capabilities{
		StructuredOutput: true,
		Streaming:        true,
		Cancellation:     true,
		Resume:           resume,
		ToolExecution:    true,
		UsageReporting:   true,
		ArtifactOutput:   true,
		Isolation:        "process",
	}
}

// Capabilities 返回能力声明（Resume 显式）。
func (h *FakeHarness) Capabilities() delegate.Capabilities { return h.caps }

// Submit 按脚本登记一次执行并铸造身份。
func (h *FakeHarness) Submit(ctx context.Context, req delegate.ExecutionRequest) (delegate.ExecutionRef, error) {
	if err := ctx.Err(); err != nil {
		return delegate.ExecutionRef{}, err
	}
	if err := req.Validate(); err != nil {
		return delegate.ExecutionRef{}, err
	}
	if err := h.caps.Validate(); err != nil {
		return delegate.ExecutionRef{}, err
	}
	if req.Resume && !h.caps.Resume.Allows() {
		// 禁止用重跑冒充续跑：拒绝时**不铸造**任何身份（不新开 Attempt）。
		return delegate.ExecutionRef{}, delegate.ErrResumeUnsupported
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.attempts[req.ExecutionID]++
	h.tokens++
	ref := delegate.ExecutionRef{
		ExecutionID: req.ExecutionID,
		AttemptID:   h.attempts[req.ExecutionID],
		SessionID:   req.SessionID,
		Token:       fmt.Sprintf("tok-%d", h.tokens),
	}
	if h.caps.Resume.Allows() {
		ref.ExternalSessionID = delegate.ExternalSessionID(
			fmt.Sprintf("ext-%s-%d", req.ExecutionID, ref.AttemptID))
	}
	h.refs[req.ExecutionID] = ref
	h.queries[req.ExecutionID] = 0
	h.cancelled[req.ExecutionID] = false
	return ref, nil
}

// Query 返回脚本里的下一个结果（末项稳定重复）。
func (h *FakeHarness) Query(ctx context.Context, ref delegate.ExecutionRef) (delegate.Result, error) {
	if err := ctx.Err(); err != nil {
		return delegate.Result{}, err
	}
	if err := ref.Validate(); err != nil {
		return delegate.Result{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.checkRef(ref); err != nil {
		return delegate.Result{}, err
	}
	if h.cancelled[ref.ExecutionID] {
		return delegate.Result{
			Lifecycle: delegate.LifecycleCancelled,
			Certainty: delegate.CertaintyKnown,
			Summary:   "已取消",
		}, nil
	}
	if len(h.script.Outcomes) == 0 {
		return delegate.Result{}, errors.New("delegatetest: FakeHarness 没有脚本化结果")
	}
	idx := h.queries[ref.ExecutionID]
	if idx >= len(h.script.Outcomes) {
		idx = len(h.script.Outcomes) - 1
	}
	h.queries[ref.ExecutionID] = idx + 1
	return cloneResult(h.script.Outcomes[idx]), nil
}

// Cancel 取消；终态后不改写（返回 ErrSealed）。
func (h *FakeHarness) Cancel(ctx context.Context, ref delegate.ExecutionRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ref.Validate(); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.checkRef(ref); err != nil {
		return err
	}
	if h.lastOutcomeTerminal(ref.ExecutionID) {
		return delegate.ErrSealed
	}
	h.cancelled[ref.ExecutionID] = true
	return nil
}

// Reconcile 返回脚本化的对账结果；未配置 ⇒ 未命中（保持 Uncertain）。
func (h *FakeHarness) Reconcile(ctx context.Context, ref delegate.ExecutionRef) (delegate.Result, error) {
	if err := ctx.Err(); err != nil {
		return delegate.Result{}, err
	}
	if err := ref.Validate(); err != nil {
		return delegate.Result{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.checkRef(ref); err != nil {
		return delegate.Result{}, err
	}
	if h.script.Reconcile != nil {
		return cloneResult(*h.script.Reconcile), nil
	}
	res := delegate.Result{
		Lifecycle:    delegate.LifecycleCompleted,
		Completeness: delegate.CompletenessFull,
		Certainty:    delegate.CertaintyUncertain,
		Summary:      "对账未命中",
	}
	return res, nil
}

// checkRef 身份必须仍是当前 Attempt。
func (h *FakeHarness) checkRef(ref delegate.ExecutionRef) error {
	cur, ok := h.refs[ref.ExecutionID]
	if !ok {
		return errors.Wrap(delegate.ErrNotFound, "delegatetest: 执行没有提交过")
	}
	return delegate.CheckAttempt(cur, ref)
}

// lastOutcomeTerminal 脚本最后一项是否终态。
func (h *FakeHarness) lastOutcomeTerminal(id delegate.ExecutionID) bool {
	if len(h.script.Outcomes) == 0 {
		return false
	}
	idx := h.queries[id]
	if idx > 0 && idx <= len(h.script.Outcomes) {
		return h.script.Outcomes[idx-1].Lifecycle.Terminal()
	}
	return h.script.Outcomes[len(h.script.Outcomes)-1].Lifecycle.Terminal()
}
