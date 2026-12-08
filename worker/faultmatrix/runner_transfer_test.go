// runner_transfer_test.go —— 矩阵行：runner 执行权转移的观测退化判定（issue #633）。
//
// faultmatrix 14 类里分区/接管格此前全是 worker 租约域，runner 侧零格——
// PlanTransfer 消费的三个观测词在分区下如何退化没有任何注入形态。本行在
// 进程内模拟分区：探测全超时经判定面（runner.JudgeHeartbeatProbes）落
// Unknown ⇒ reconcile_first；同场景被误报成 expired 则走 direct+fence——
// 两条分路必须可分辨（断言打在差异上）。真分区格以 requiresEnv+localFact
// 登记（对齐「需要真环境时不许静默跳过」纪律）。

package faultmatrix

import (
	"testing"

	"github.com/yi-nology/goagent-kernel/artifact"
	"github.com/yi-nology/goagent-kernel/backend"
	"github.com/yi-nology/goagent-kernel/controlplane"
	"github.com/yi-nology/goagent-kernel/delegate"
	"github.com/yi-nology/goagent-kernel/runner"
)

// baseRunnerTransfer 合成的合法转移输入（能力/隔离/配额全满足——让分路只由观测词决定）。
func baseRunnerTransfer() runner.TransferInput {
	desc := runner.Descriptor{
		ID:           "exec-old",
		Capabilities: []delegate.Capability{"shell"},
		Isolation:    backend.IsolationContainer,
		Regions:      []string{"cn-north"},
		Workspaces:   []artifact.WorkspaceRef{{ID: "ws-1", Scope: "run", Owner: "tenant-a"}},
		Commands:     controlplane.FullCommandSupport(),
		Capacity:     runner.Resources{CPU: 8, MemoryBytes: 16 << 30, Slots: 4},
	}
	return runner.TransferInput{
		OldRunner:     "exec-old",
		NewRunner:     "exec-new",
		OldEpoch:      3,
		NewDescriptor: desc,
		Requirements: runner.Requirements{
			Capabilities: []delegate.Capability{"shell"},
			MinIsolation: backend.IsolationProcess,
			Region:       "cn-north",
			Workspaces:   []artifact.WorkspaceRef{{ID: "ws-1", Scope: "run", Owner: "tenant-a"}},
			Commands:     []controlplane.CommandType{controlplane.ActionPause},
			Resources:    runner.Resources{CPU: 2, MemoryBytes: 1 << 30, Slots: 1},
		},
		Available: desc.Capacity,
	}
}

func runRunnerTransferObservationPartition(t *testing.T) {
	in := baseRunnerTransfer()

	// 分区观测：探测全超时（判定面产出 Unknown）+ 可读空账（None）。
	in.Heartbeat = runner.JudgeHeartbeatProbes(3, 0)
	in.Effects = runner.JudgeEffects(runner.EffectEvidence{LedgerReadable: true})
	d, err := runner.PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败: %v", err)
	}
	if d.Action != runner.TransferReconcileFirst {
		t.Fatalf("分区失联（探测超时落 unknown）应先对账，实得 %s（%s）", d.Action, d.Reason)
	}

	// 对照格：同场景误报 expired 的分路——direct+fence。误报与如实观测的
	// 分路必须可分辨，否则「观测造假」在矩阵里不可观测。
	in.Heartbeat = runner.HeartbeatExpired
	misreported, err := runner.PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败: %v", err)
	}
	if misreported.Action != runner.TransferDirect || !misreported.RequiresFence {
		t.Fatalf("误报 expired 应走 direct+fence（对照分路），实得 %+v", misreported)
	}

	// 对账造假的对照：账本读不了被按 none 放行 ⇒ 直达 direct——
	// 而「确认没施加」的唯一合法来源是可读且无记录的账本。
	in.Heartbeat = runner.JudgeHeartbeatProbes(3, 1) // 有应答：alive
	in.Effects = runner.EffectsNone                  // 造假：账本根本读不了却说 none
	forged, err := runner.PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败: %v", err)
	}
	if forged.Action != runner.TransferDirect {
		t.Fatalf("前置不成立：alive+none 应直达 direct，实得 %s", forged.Action)
	}
	in.Effects = runner.JudgeEffects(runner.EffectEvidence{LedgerReadable: false, Completed: 1})
	honest, err := runner.PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败: %v", err)
	}
	if honest.Action != runner.TransferReconcileFirst {
		t.Fatalf("账本读不了必须落 unknown（先对账），实得 %s（%s）", honest.Action, honest.Reason)
	}
}
