// Package runnertest —— 执行体选择器的**共享契约套件**（K-05 / issue #581）。
//
// 生命周期: Experimental（v0.86.0 定级）。
//
// 宿主的调度侧（如 goagent-runtime 的执行机选择）把 `runner.Match`/`runner.Select`
// 接到自己的存储/在线上报面后，用本套件验收：四类拒绝原因可判、亲和命中、
// 无候选可判、同一输入选择结果确定。本仓接入见 `runner/selector_contract_test.go`。
// 套件只判**语义**，不提供实现；适配器跑不起来即 `t.Fatalf`，不 `t.Skip`
// （显式接入＝声明满足契约）。
//
// harness 的 `Install` 负责把候选执行体装进被测存储（清空旧候选）；每格
// 用新的 harness，避免用例间互相污染。配额/容量判据用声明容量表达——
// 宿主的实时可用量由实现自行处理，套件只判「容量不足必须拒绝」这一面。
// # 接入契约（统一判据，issue #635）
//
//   - **入口清单**：`Run`（选择器 7 场景）+ `RunObservation`（观测生产 10 场景，
//     #633）——宿主的调度侧接 `Run`、观测生产侧接 `RunObservation`，两侧都
//     在宿主职责内时**都接**才算接入。
//
//   - **硬失败口径**：入口一律 `t.Fatalf` / `t.Errorf`，不 `t.Skip`。
//
//   - **最小适配样板**：
//
//     func harness(t *testing.T) runnertest.Harness {
//     return runnertest.Harness{Install: myInstall, Select: mySelect}
//     }
//     func TestSelectorContract(t *testing.T) { runnertest.Run(t, harness) }
package runnertest

import (
	"context"
	"fmt"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/artifact"
	"github.com/yi-nology/goagent-kernel/backend"
	"github.com/yi-nology/goagent-kernel/delegate"
	"github.com/yi-nology/goagent-kernel/runner"
)

// Harness 被测选择器的测试面。
type Harness struct {
	// Install 用给定候选重建选择器：清空并写入 descs（容量由 Descriptor
	// 自带；实时可用量由实现自行上报）。
	Install func(t *testing.T, descs []runner.Descriptor)
	// Select 调被测选择器（应返回 runner.ErrNoCandidate 当无候选满足）。
	Select func(ctx context.Context, req runner.Requirements) (runner.Descriptor, error)
}

// Run 跑完整契约套件。
func Run(t *testing.T, newHarness func(t *testing.T) Harness) {
	if newHarness == nil {
		t.Fatal("runnertest: newHarness 为空（没有可测实现）")
	}
	ctx := context.Background()

	runCheck := func(name string, fn func(*testing.T, context.Context, Harness) error) {
		t.Run(name, func(t *testing.T) {
			if err := fn(t, ctx, open(t, newHarness)); err != nil {
				t.Fatal(err)
			}
		})
	}

	runCheck("SelectsMatchingCandidate", checkSelectsMatching)
	runCheck("MissingCapabilityIsRejected", checkMissingCapabilityRejected)
	runCheck("IsolationInsufficientIsRejected", checkIsolationRejected)
	runCheck("QuotaInsufficientIsRejected", checkQuotaRejected)
	runCheck("AffinityIsRejected", checkAffinityRejected)
	runCheck("EmptyCandidateSetIsRejected", checkEmptyRejected)
	runCheck("SelectionIsDeterministic", checkDeterministicSelection)
}

func checkSelectsMatching(t *testing.T, ctx context.Context, h Harness) error {
	a := descriptor("exec-a", func(d *runner.Descriptor) { d.Capabilities = []delegate.Capability{"shell"} })
	b := descriptor("exec-b", func(d *runner.Descriptor) { d.Capabilities = []delegate.Capability{"browser"} })
	h.Install(t, []runner.Descriptor{a, b})
	got, err := h.Select(ctx, requirements(func(r *runner.Requirements) {
		r.Capabilities = []delegate.Capability{"shell"}
	}))
	if err != nil {
		return fmt.Errorf("runnertest: Select 失败：%w", err)
	}
	if got.ID != "exec-a" {
		return fmt.Errorf("选中 %s，期望 exec-a", got.ID)
	}
	return nil
}

func checkMissingCapabilityRejected(t *testing.T, ctx context.Context, h Harness) error {
	h.Install(t, []runner.Descriptor{descriptor("exec-a", nil)})
	_, err := h.Select(ctx, requirements(func(r *runner.Requirements) {
		r.Capabilities = []delegate.Capability{"gpu"}
	}))
	if !errors.Is(err, runner.ErrNoCandidate) {
		return fmt.Errorf("缺能力应返回 ErrNoCandidate，实际 %v", err)
	}
	return nil
}

func checkIsolationRejected(t *testing.T, ctx context.Context, h Harness) error {
	h.Install(t, []runner.Descriptor{descriptor("exec-a", func(d *runner.Descriptor) {
		d.Isolation = backend.IsolationProcess
	})})
	_, err := h.Select(ctx, requirements(func(r *runner.Requirements) {
		r.MinIsolation = backend.IsolationVM
	}))
	if !errors.Is(err, runner.ErrNoCandidate) {
		return fmt.Errorf("隔离不足应返回 ErrNoCandidate，实际 %v", err)
	}
	return nil
}

func checkQuotaRejected(t *testing.T, ctx context.Context, h Harness) error {
	a := descriptor("exec-a", func(d *runner.Descriptor) { d.Capacity = runner.Resources{} })
	b := descriptor("exec-b", nil)
	h.Install(t, []runner.Descriptor{a, b})
	got, err := h.Select(ctx, requirements(func(r *runner.Requirements) {
		r.Resources = runner.Resources{CPU: 1, MemoryBytes: 1 << 20, Slots: 1}
	}))
	if err != nil {
		return fmt.Errorf("应选到容量足够的 exec-b：%w", err)
	}
	if got.ID != "exec-b" {
		return fmt.Errorf("选中 %s，期望 exec-b", got.ID)
	}
	h.Install(t, []runner.Descriptor{descriptor("exec-a", func(d *runner.Descriptor) {
		d.Capacity = runner.Resources{}
	}), descriptor("exec-b", func(d *runner.Descriptor) {
		d.Capacity = runner.Resources{CPU: 1, MemoryBytes: 1, Slots: 1}
	})})
	if _, err := h.Select(ctx, requirements(func(r *runner.Requirements) {
		r.Resources = runner.Resources{CPU: 1, Slots: 2}
	})); !errors.Is(err, runner.ErrNoCandidate) {
		return fmt.Errorf("全部容量不足应返回 ErrNoCandidate，实际 %v", err)
	}
	return nil
}

func checkAffinityRejected(t *testing.T, ctx context.Context, h Harness) error {
	a := descriptor("exec-a", func(d *runner.Descriptor) {
		d.Regions = []string{"cn-north"}
		d.Workspaces = []artifact.WorkspaceRef{{ID: "ws-1", Scope: "run", Owner: "tenant-a"}}
	})
	h.Install(t, []runner.Descriptor{a})
	if _, err := h.Select(ctx, requirements(func(r *runner.Requirements) {
		r.Region = "eu-west"
	})); !errors.Is(err, runner.ErrNoCandidate) {
		return fmt.Errorf("区域不命中应返回 ErrNoCandidate，实际 %v", err)
	}
	if _, err := h.Select(ctx, requirements(func(r *runner.Requirements) {
		r.Workspaces = []artifact.WorkspaceRef{{ID: "ws-2"}}
	})); !errors.Is(err, runner.ErrNoCandidate) {
		return fmt.Errorf("工作区不命中应返回 ErrNoCandidate，实际 %v", err)
	}
	if got, err := h.Select(ctx, requirements(func(r *runner.Requirements) {
		r.Region = "cn-north"
		r.Workspaces = []artifact.WorkspaceRef{{ID: "ws-1", Scope: "run", Owner: "tenant-a"}}
	})); err != nil || got.ID != "exec-a" {
		return fmt.Errorf("亲和命中应选中 exec-a：%v %v", got.ID, err)
	}
	return nil
}

func checkEmptyRejected(t *testing.T, ctx context.Context, h Harness) error {
	h.Install(t, nil)
	if _, err := h.Select(ctx, requirements(nil)); !errors.Is(err, runner.ErrNoCandidate) {
		return fmt.Errorf("空候选应返回 ErrNoCandidate，实际 %v", err)
	}
	return nil
}

func checkDeterministicSelection(t *testing.T, ctx context.Context, h Harness) error {
	a := descriptor("exec-b", nil)
	b := descriptor("exec-a", nil)
	h.Install(t, []runner.Descriptor{a, b})
	first, err := h.Select(ctx, requirements(nil))
	if err != nil {
		return fmt.Errorf("runnertest: Select 失败：%w", err)
	}
	second, err := h.Select(ctx, requirements(nil))
	if err != nil {
		return fmt.Errorf("runnertest: Select 第二次失败：%w", err)
	}
	if first.ID != second.ID {
		return fmt.Errorf("同一输入两次选择不同：%s vs %s", first.ID, second.ID)
	}
	return nil
}

func open(t *testing.T, newHarness func(t *testing.T) Harness) Harness {
	t.Helper()
	h := newHarness(t)
	if h.Install == nil || h.Select == nil {
		t.Fatal("runnertest: Harness 的 Install/Select 不能为空")
	}
	return h
}

func descriptor(id string, mutate func(*runner.Descriptor)) runner.Descriptor {
	d := runner.Descriptor{
		ID:        id,
		Isolation: backend.IsolationContainer,
		Capacity:  runner.Resources{CPU: 4, MemoryBytes: 1 << 30, Slots: 2},
	}
	if mutate != nil {
		mutate(&d)
	}
	return d
}

func requirements(mutate func(*runner.Requirements)) runner.Requirements {
	r := runner.Requirements{
		MinIsolation: backend.IsolationNone,
		Resources:    runner.Resources{CPU: 1, MemoryBytes: 1 << 20, Slots: 1},
	}
	if mutate != nil {
		mutate(&r)
	}
	return r
}
