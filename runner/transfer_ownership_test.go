package runner

import (
	"context"
	"sync"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/ownership"
)

// TestDirectTransferFencesOldEpoch 钉住 PlanTransfer 与 ownership 的联调口径：
// PlanTransfer 判 transfer_direct + RequiresFence 之后，宿主必须走 ownership
// 的两阶段转移；确认换代后旧代提交被栅栏拒绝、新代提交放行。
//
// 本文件是**测试面**：生产代码不 import ownership（三平面 C→R 禁止），
// 联调证据放在测试里，不把恢复面拉进控制面依赖图。
func TestDirectTransferFencesOldEpoch(t *testing.T) {
	ctx := context.Background()
	domain := ownership.Domain("run-1")
	authority, err := ownership.NewMemoryAuthority(ownership.RegionMap{domain: "region-a"})
	if err != nil {
		t.Fatalf("NewMemoryAuthority 失败：%v", err)
	}
	oldGrant, err := authority.Owner(ctx, domain)
	if err != nil {
		t.Fatalf("Owner 失败：%v", err)
	}

	in := baseTransfer()
	in.OldEpoch = uint64(oldGrant.Epoch)
	in.Heartbeat = HeartbeatAlive
	in.Effects = EffectsApplied
	plan, err := PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	if plan.Action != TransferDirect || !plan.RequiresFence {
		t.Fatalf("应判直接转移且要求栅栏：%+v", plan)
	}

	transfer, err := authority.BeginTransfer(ctx, ownership.TransferRequest{
		Domain: domain,
		From:   oldGrant.Region,
		Token:  oldGrant.Token,
		To:     "region-b",
	})
	if err != nil {
		t.Fatalf("BeginTransfer 失败：%v", err)
	}
	newGrant, err := authority.ConfirmTransfer(ctx, ownership.ConfirmRequest{
		ID:    transfer.ID,
		Token: transfer.Token,
		By:    "region-b",
	})
	if err != nil {
		t.Fatalf("ConfirmTransfer 失败：%v", err)
	}
	if newGrant.Epoch <= oldGrant.Epoch {
		t.Fatalf("确认换代后代次未提升：old=%d new=%d", oldGrant.Epoch, newGrant.Epoch)
	}

	if err := authority.Fence(ctx, oldGrant.Commit()); !errors.Is(err, ownership.ErrStaleEpoch) {
		t.Fatalf("旧代提交应被 ErrStaleEpoch 拒绝，实际 %v", err)
	}
	if err := authority.Fence(ctx, newGrant.Commit()); err != nil {
		t.Fatalf("新代提交应放行，实际 %v", err)
	}
}

// TestConcurrentFenceAfterTransfer 并发用例：换代后任意时刻旧代提交都不得
// 被放行，新代提交都不得被拒——栅栏判定不随并发时序漂移。
func TestConcurrentFenceAfterTransfer(t *testing.T) {
	ctx := context.Background()
	domain := ownership.Domain("run-2")
	authority, err := ownership.NewMemoryAuthority(ownership.RegionMap{domain: "region-a"})
	if err != nil {
		t.Fatalf("NewMemoryAuthority 失败：%v", err)
	}
	oldGrant, err := authority.Owner(ctx, domain)
	if err != nil {
		t.Fatalf("Owner 失败：%v", err)
	}
	transfer, err := authority.BeginTransfer(ctx, ownership.TransferRequest{
		Domain: domain,
		From:   oldGrant.Region,
		Token:  oldGrant.Token,
		To:     "region-b",
	})
	if err != nil {
		t.Fatalf("BeginTransfer 失败：%v", err)
	}
	newGrant, err := authority.ConfirmTransfer(ctx, ownership.ConfirmRequest{
		ID:    transfer.ID,
		Token: transfer.Token,
		By:    "region-b",
	})
	if err != nil {
		t.Fatalf("ConfirmTransfer 失败：%v", err)
	}

	const n = 32
	oldErrs := make([]error, n)
	newErrs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(2)
		idx := i
		go func() {
			defer wg.Done()
			oldErrs[idx] = authority.Fence(ctx, oldGrant.Commit())
		}()
		go func() {
			defer wg.Done()
			newErrs[idx] = authority.Fence(ctx, newGrant.Commit())
		}()
	}
	wg.Wait()
	for i := 0; i < n; i++ {
		if !errors.Is(oldErrs[i], ownership.ErrStaleEpoch) {
			t.Fatalf("第 %d 次旧代提交未按陈旧拒绝：%v", i, oldErrs[i])
		}
		if newErrs[i] != nil {
			t.Fatalf("第 %d 次新代提交被拒：%v", i, newErrs[i])
		}
	}
}
