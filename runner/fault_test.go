// fault_test.go —— fault-injection 层的执行权转移与栅栏注入形态（K-05 / issue #608）。
//
// 把最贵的接管故障面（旧代迟到提交撞 ErrStaleEpoch、心跳未知/副作用未知强制先
// 对账而非直接转移）提升进 make fault-injection 层。
package runner

import (
	"context"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/ownership"
)

// TestFaultRunnerStaleEpochRejectedAfterTransfer K-05 故障注入：执行权经两阶段
// 转移换代后，旧执行体持旧代次迟到提交必须被 ownership.ErrStaleEpoch 拦截。
func TestFaultRunnerStaleEpochRejectedAfterTransfer(t *testing.T) {
	ctx := context.Background()
	domain := ownership.Domain("fault-run-1")
	auth, err := ownership.NewMemoryAuthority(ownership.RegionMap{domain: "region-a"})
	if err != nil {
		t.Fatal(err)
	}
	oldGrant, err := auth.Owner(ctx, domain)
	if err != nil {
		t.Fatal(err)
	}

	in := baseTransfer()
	in.OldEpoch = uint64(oldGrant.Epoch)
	in.Heartbeat = HeartbeatExpired
	in.Effects = EffectsNone
	plan, err := PlanTransfer(in)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Action != TransferDirect || !plan.RequiresFence {
		t.Fatalf("合法直接转移必须要求栅栏：%+v", plan)
	}

	prop, err := auth.BeginTransfer(ctx, ownership.TransferRequest{
		Domain: domain, From: oldGrant.Region, Token: oldGrant.Token, To: "region-b",
	})
	if err != nil {
		t.Fatal(err)
	}
	newGrant, err := auth.ConfirmTransfer(ctx, ownership.ConfirmRequest{
		ID: prop.ID, Token: prop.Token, By: "region-b",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 旧代迟到提交必须被围栏拦截
	if err := auth.Fence(ctx, oldGrant.Commit()); !errors.Is(err, ownership.ErrStaleEpoch) {
		t.Fatalf("换代后旧代提交必须报 ErrStaleEpoch，实得 %v", err)
	}
	// 新代提交必须放行
	if err := auth.Fence(ctx, newGrant.Commit()); err != nil {
		t.Fatalf("新代提交被误拒：%v", err)
	}
}

// TestFaultRunnerUnknownHeartbeatAndEffectsForceReconcile K-05 故障注入：
// 心跳未知（即使副作用已知）与副作用未知（未对账）一律强制 reconcile_first，
// 对账后仍未知则强制 adjudicate_first——不得绕过对账直接放行转移。
func TestFaultRunnerUnknownHeartbeatAndEffectsForceReconcile(t *testing.T) {
	in := baseTransfer()
	in.Heartbeat = HeartbeatUnknown
	in.Effects = EffectsApplied
	plan, err := PlanTransfer(in)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Action != TransferReconcileFirst || plan.RequiresFence {
		t.Fatalf("心跳未知必须强制 reconcile_first，不得直接转移：%+v", plan)
	}

	in2 := baseTransfer()
	in2.Heartbeat = HeartbeatExpired
	in2.Effects = EffectsUnknown
	in2.Reconciled = false
	plan2, err := PlanTransfer(in2)
	if err != nil {
		t.Fatal(err)
	}
	if plan2.Action != TransferReconcileFirst {
		t.Fatalf("未对账的未知副作用必须强制 reconcile_first：%+v", plan2)
	}

	in2.Reconciled = true
	plan3, err := PlanTransfer(in2)
	if err != nil {
		t.Fatal(err)
	}
	if plan3.Action != TransferAdjudicateFirst {
		t.Fatalf("对账后仍未知的副作用必须强制 adjudicate_first：%+v", plan3)
	}
}
