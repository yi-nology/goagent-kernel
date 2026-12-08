// mutation_test.go —— 坏实现变异验证（issue #607）：证明 runnertest 套件**有牙齿**，
// 打破与 runner.Select 的自证循环。每类坏实现必须被对应的 check* 判据明确打红。
package runnertest

import (
	"context"
	"testing"

	"github.com/yi-nology/goagent-kernel/runner"
)

func badHarness(selectFn func(descs []runner.Descriptor, req runner.Requirements) (runner.Descriptor, error)) Harness {
	var installed []runner.Descriptor
	return Harness{
		Install: func(_ *testing.T, descs []runner.Descriptor) {
			installed = append([]runner.Descriptor(nil), descs...)
		},
		Select: func(_ context.Context, req runner.Requirements) (runner.Descriptor, error) {
			return selectFn(installed, req)
		},
	}
}

// TestSuiteCatchesMissingCapabilityAllowed 变异 1：忽略能力要求的坏实现必须被抓出。
func TestSuiteCatchesMissingCapabilityAllowed(t *testing.T) {
	h := badHarness(func(descs []runner.Descriptor, req runner.Requirements) (runner.Descriptor, error) {
		req.Capabilities = nil // 变异：放行缺能力
		return runner.Select(req, descs, func(d runner.Descriptor) runner.Resources { return d.Capacity })
	})
	if err := checkMissingCapabilityRejected(t, context.Background(), h); err == nil {
		t.Fatal("缺能力仍放行的坏实现未被 checkMissingCapabilityRejected 判红")
	}
}

// TestSuiteCatchesInsufficientIsolationAllowed 变异 2：忽略隔离下限的坏实现必须被抓出。
func TestSuiteCatchesInsufficientIsolationAllowed(t *testing.T) {
	h := badHarness(func(descs []runner.Descriptor, req runner.Requirements) (runner.Descriptor, error) {
		req.MinIsolation = 0 // 变异：放行隔离不足
		return runner.Select(req, descs, func(d runner.Descriptor) runner.Resources { return d.Capacity })
	})
	if err := checkIsolationRejected(t, context.Background(), h); err == nil {
		t.Fatal("隔离不足仍放行的坏实现未被 checkIsolationRejected 判红")
	}
}

// TestSuiteCatchesNonDeterministicSelection 变异 3：同输入两次选择不同的坏实现必须被抓出。
func TestSuiteCatchesNonDeterministicSelection(t *testing.T) {
	calls := 0
	h := badHarness(func(descs []runner.Descriptor, _ runner.Requirements) (runner.Descriptor, error) {
		d := descs[calls%len(descs)] // 变异：轮询切换，破坏确定性
		calls++
		return d, nil
	})
	if err := checkDeterministicSelection(t, context.Background(), h); err == nil {
		t.Fatal("同输入两次选择不同的坏实现未被 checkDeterministicSelection 判红")
	}
}

// TestSuiteCatchesQuotaInsufficientAllowed 变异 4：忽略容量上限的坏实现必须被抓出。
func TestSuiteCatchesQuotaInsufficientAllowed(t *testing.T) {
	h := badHarness(func(descs []runner.Descriptor, _ runner.Requirements) (runner.Descriptor, error) {
		return descs[0], nil // 变异：直接返回第一个候选，不校验容量
	})
	if err := checkQuotaRejected(t, context.Background(), h); err == nil {
		t.Fatal("容量不足仍放行的坏实现未被 checkQuotaRejected 判红")
	}
}

// TestSuiteCatchesAffinityIgnored 变异 5：忽略区域/工作区亲和的坏实现必须被抓出。
func TestSuiteCatchesAffinityIgnored(t *testing.T) {
	h := badHarness(func(descs []runner.Descriptor, req runner.Requirements) (runner.Descriptor, error) {
		req.Region = ""
		req.Workspaces = nil // 变异：剥离亲和要求
		return runner.Select(req, descs, func(d runner.Descriptor) runner.Resources { return d.Capacity })
	})
	if err := checkAffinityRejected(t, context.Background(), h); err == nil {
		t.Fatal("忽略亲和冲突的坏实现未被 checkAffinityRejected 判红")
	}
}

// TestSuiteCatchesEmptyCandidateSetAllowed 变异 6：空候选不报 ErrNoCandidate 的坏实现必须被抓出。
func TestSuiteCatchesEmptyCandidateSetAllowed(t *testing.T) {
	h := badHarness(func(_ []runner.Descriptor, _ runner.Requirements) (runner.Descriptor, error) {
		return runner.Descriptor{ID: "ghost"}, nil // 变异：空候选仍造假返回
	})
	if err := checkEmptyRejected(t, context.Background(), h); err == nil {
		t.Fatal("空候选仍放行的坏实现未被 checkEmptyRejected 判红")
	}
}
