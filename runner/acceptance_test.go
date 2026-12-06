package runner

import (
	"context"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/ownership"
	"github.com/yi-nology/goagent-kernel/scheduling"
)

// TestHeartbeatRecoveryChain 钉住「心跳失联 → 对账 → 裁决 → 接管 → 栅栏」
// 的判定链：每一步只由上一观察驱动，未知不得被推断成已停止/已施加。
func TestHeartbeatRecoveryChain(t *testing.T) {
	ctx := context.Background()
	in := baseTransfer()
	in.Heartbeat = HeartbeatUnknown
	in.Effects = EffectsUnknown

	d, err := PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	if d.Action != TransferReconcileFirst {
		t.Fatalf("心跳未知应先对账：%+v", d)
	}

	in.Heartbeat = HeartbeatExpired
	d, err = PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	if d.Action != TransferReconcileFirst {
		t.Fatalf("副作用未知且未对账应先对账：%+v", d)
	}

	in.Reconciled = true
	d, err = PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	if d.Action != TransferAdjudicateFirst {
		t.Fatalf("对账后仍未知应裁决：%+v", d)
	}

	// 裁决结论：副作用已施加 ⇒ 直接接管，且必须凭新代次栅栏旧提交。
	in.Effects = EffectsApplied
	d, err = PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	if d.Action != TransferDirect || !d.RequiresFence {
		t.Fatalf("裁决后应直接转移并栅栏：%+v", d)
	}

	domain := ownership.Domain("run-chain")
	authority, err := ownership.NewMemoryAuthority(ownership.RegionMap{domain: "region-a"})
	if err != nil {
		t.Fatalf("NewMemoryAuthority 失败：%v", err)
	}
	oldGrant, err := authority.Owner(ctx, domain)
	if err != nil {
		t.Fatalf("Owner 失败：%v", err)
	}
	transfer, err := authority.BeginTransfer(ctx, ownership.TransferRequest{
		Domain: domain, From: oldGrant.Region, Token: oldGrant.Token, To: "region-b",
	})
	if err != nil {
		t.Fatalf("BeginTransfer 失败：%v", err)
	}
	if _, err := authority.ConfirmTransfer(ctx, ownership.ConfirmRequest{
		ID: transfer.ID, Token: transfer.Token, By: "region-b",
	}); err != nil {
		t.Fatalf("ConfirmTransfer 失败：%v", err)
	}
	if err := authority.Fence(ctx, oldGrant.Commit()); !errors.Is(err, ownership.ErrStaleEpoch) {
		t.Fatalf("旧执行体提交应被栅栏拒绝，实际 %v", err)
	}
}

// TestQuotaSnapshotDrivesMatch 配额余量进入 Match 的可用量闸：
// 余额耗尽 ⇒ 配额不足；归还后恢复可匹配。配额账本本身归 scheduling。
func TestQuotaSnapshotDrivesMatch(t *testing.T) {
	ctx := context.Background()
	qs, err := scheduling.NewMemQuotaStore(map[string]int64{"exec-a": 2})
	if err != nil {
		t.Fatalf("NewMemQuotaStore 失败：%v", err)
	}
	lease, err := qs.Reserve(ctx, "exec-a", 2)
	if err != nil {
		t.Fatalf("Reserve 失败：%v", err)
	}
	desc := baseDescriptor()
	req := baseRequirements()
	req.Resources = Resources{CPU: 1, MemoryBytes: 1 << 20, Slots: 1}

	available := func() Resources {
		return Resources{
			CPU:         desc.Capacity.CPU,
			MemoryBytes: desc.Capacity.MemoryBytes,
			Slots:       int(qs.Usage("exec-a").Remaining()),
		}
	}
	v, err := Match(desc, req, available())
	if err != nil {
		t.Fatalf("Match 失败：%v", err)
	}
	if v.OK {
		t.Fatal("配额耗尽时不应匹配（配额不足必须拒绝）")
	}
	if err := qs.Release(ctx, lease); err != nil {
		t.Fatalf("Release 失败：%v", err)
	}
	v, err = Match(desc, req, available())
	if err != nil {
		t.Fatalf("Match 失败：%v", err)
	}
	if !v.OK {
		t.Fatalf("归还后应恢复匹配：%+v", v)
	}
}
