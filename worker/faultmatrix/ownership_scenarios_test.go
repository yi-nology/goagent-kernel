// ownership_scenarios_test.go —— 执行模型 × 所有权语义矩阵的场景执行体
// （issue #631）。跨包的 Test 函数编译进各自的测试二进制、不可 import，
// 所以矩阵格子一律指向本文件的本地场景——它们用**同一批生产判据面**
//（handoff Desk / ownership Authority / taskboard Board / runner PlanTransfer）
// 组合出该格要判的语义，不复制判定逻辑。

package faultmatrix

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/oekit/concurrency/async"
	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/handoff"
	"github.com/yi-nology/goagent-kernel/ownership"
	"github.com/yi-nology/goagent-kernel/runner"
)

// —— 跨进程交接（handoff）行 ——

// runHandoffUniqueAuthority 同一交接单并发领取：恰好一个负责人（唯一权威的
// 交接形态），败者可观测 ErrTaken。
func runHandoffUniqueAuthority(t *testing.T) {
	ctx := context.Background()
	desk := newFaultDesk(t)
	ticket := offerFaultTicket(t, desk, "om-unique")
	const takers = 8
	var mu sync.Mutex
	winners, losers := 0, 0
	var wg sync.WaitGroup
	for range takers {
		wg.Add(1)
		async.GoSafe(func() {
			defer wg.Done()
			_, err := desk.Take(ctx, ticket.Key, "agent-dst")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				winners++
			case errors.Is(err, handoff.ErrTaken):
				losers++
			default:
				t.Errorf("败者形态不可辨认: %v", err)
			}
		})
	}
	wg.Wait()
	if winners != 1 || losers != takers-1 {
		t.Fatalf("并发领取必须恰好一个负责人（winners=%d losers=%d）", winners, losers)
	}
}

// runHandoffAtomicity 交接原子性：领取后取消必撞 ErrTaken（交接单不能被
// 发起方单方面收回撕掉在途负责人），凭令牌回执恰好一次收场。
func runHandoffAtomicity(t *testing.T) {
	ctx := context.Background()
	desk := newFaultDesk(t)
	ticket := offerFaultTicket(t, desk, "om-atomic")
	handle, err := desk.Take(ctx, ticket.Key, "agent-dst")
	if err != nil {
		t.Fatalf("领取失败: %v", err)
	}
	if err := desk.Cancel(ctx, ticket.Key, "agent-src"); !errors.Is(err, handoff.ErrTaken) {
		t.Fatalf("已领取后取消必须 ErrTaken（不得撕掉在途交接），实得 %v", err)
	}
	if err := desk.Reply(ctx, ticket.Key, handle.Token, handoff.Receipt{
		Status: handoff.ReceiptCompleted, Summary: "原子交接收场",
	}); err != nil {
		t.Fatalf("回执应成功: %v", err)
	}
	// 第二份回执必拒：终态只结算一次。
	if err := desk.Reply(ctx, ticket.Key, handle.Token, handoff.Receipt{
		Status: handoff.ReceiptCompleted, Summary: "重复回执",
	}); !errors.Is(err, handoff.ErrAlreadySettled) {
		t.Fatalf("重复回执必须 ErrAlreadySettled，实得 %v", err)
	}
}

// runHandoffGenerationFencing 交接代次：过期后迟到回执必拒（ErrExpired），
// 过期落态后重交同 Key 必须开新代（代次严格递增——迟到者凭代次被判旧持有者）。
func runHandoffGenerationFencing(t *testing.T) {
	ctx := context.Background()
	desk := newFaultDesk(t)
	ticket := offerFaultTicket(t, desk, "om-gen")
	handle, err := desk.Take(ctx, ticket.Key, "agent-dst")
	if err != nil {
		t.Fatal(err)
	}
	desk.advance(2 * time.Minute) // 越过 TTL
	if err := desk.Reply(ctx, ticket.Key, handle.Token, handoff.Receipt{
		Status: handoff.ReceiptCompleted, Summary: "迟到回执",
	}); !errors.Is(err, handoff.ErrExpired) {
		t.Fatalf("过期后迟到回执必须 ErrExpired，实得 %v", err)
	}
	renewed, err := desk.Offer(ctx, handoff.Ticket{
		Key: ticket.Key, From: "agent-src", To: "agent-dst",
		Payload: []byte("p"), ReplyTo: "src-inbox", TTL: time.Minute,
	})
	if err != nil {
		t.Fatalf("过期落态后重交应成功: %v", err)
	}
	if renewed.Generation <= ticket.Generation {
		t.Fatalf("重交代次必须严格递增（%d → %d）", ticket.Generation, renewed.Generation)
	}
}

// runHandoffReceiptDelivery 回执送达：回执按 ReplyTo 寻址（不假设「谁交的
// 回给谁」），非指定接收方领取必拒（ErrNotAddressee）。
func runHandoffReceiptDelivery(t *testing.T) {
	ctx := context.Background()
	desk := newFaultDesk(t)
	ticket := offerFaultTicket(t, desk, "om-receipt")
	if _, err := desk.Take(ctx, ticket.Key, "agent-other"); !errors.Is(err, handoff.ErrNotAddressee) {
		t.Fatalf("非指定接收方领取必须 ErrNotAddressee，实得 %v", err)
	}
	handle, err := desk.Take(ctx, ticket.Key, "agent-dst")
	if err != nil {
		t.Fatal(err)
	}
	if err := desk.Reply(ctx, ticket.Key, handle.Token, handoff.Receipt{
		Status: handoff.ReceiptCompleted, Summary: "寻址回执",
	}); err != nil {
		t.Fatal(err)
	}
	deliveries, err := desk.Deliveries(ctx, "src-inbox")
	if err != nil {
		t.Fatal(err)
	}
	if len(deliveries) != 1 {
		t.Fatalf("回执必须送达 ReplyTo 地址（实得 %d 份）", len(deliveries))
	}
}

// —— 跨区域权威（ownership）行 ——

// runOwnershipUniqueAuthority 并发确认同一回执：权威恰好换一次代（不得产生
// 两代），全部收敛到同一授权。
func runOwnershipUniqueAuthority(t *testing.T) {
	ctx := context.Background()
	auth := newFaultAuthority(t)
	grant, err := auth.Owner(ctx, "d-1")
	if err != nil {
		t.Fatal(err)
	}
	tr, err := auth.BeginTransfer(ctx, ownership.TransferRequest{
		Domain: "d-1", From: grant.Region, Token: grant.Token, To: "region-b",
	})
	if err != nil {
		t.Fatal(err)
	}
	const confirmers = 8
	var mu sync.Mutex
	var first ownership.Grant
	var count int
	var wg sync.WaitGroup
	for range confirmers {
		wg.Add(1)
		async.GoSafe(func() {
			defer wg.Done()
			g, err := auth.ConfirmTransfer(ctx, ownership.ConfirmRequest{ID: tr.ID, Token: tr.Token, By: "region-b"})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("并发确认失败（应幂等收敛）: %v", err)
				return
			}
			if count == 0 {
				first = g
			} else if g.Token != first.Token || g.Epoch != first.Epoch {
				t.Errorf("并发确认产生两代（%+v vs %+v）", first, g)
			}
			count++
		})
	}
	wg.Wait()
	if count != confirmers || first.Epoch != tr.Candidate {
		t.Fatalf("并发确认收敛异常（count=%d epoch=%d candidate=%d）", count, first.Epoch, tr.Candidate)
	}
}

// runOwnershipGenerationFencing 换代 fencing：候选代次恒为当前+1、确认
// 原子换代、旧代提交必拒（ErrStaleEpoch）、伪造未来代次必拒
// （ErrEpochUnconfirmed）。
func runOwnershipGenerationFencing(t *testing.T) {
	ctx := context.Background()
	auth := newFaultAuthority(t)
	grant, err := auth.Owner(ctx, "d-1")
	if err != nil {
		t.Fatal(err)
	}
	tr, err := auth.BeginTransfer(ctx, ownership.TransferRequest{
		Domain: "d-1", From: grant.Region, Token: grant.Token, To: "region-b",
	})
	if err != nil {
		t.Fatal(err)
	}
	if tr.Candidate != grant.Epoch+1 {
		t.Fatalf("候选代次 %d ≠ 当前 %d + 1", tr.Candidate, grant.Epoch)
	}
	forged := grant.Commit()
	forged.Epoch = tr.Candidate
	if err := auth.Fence(ctx, forged); !errors.Is(err, ownership.ErrEpochUnconfirmed) {
		t.Fatalf("伪造候选代次必须 ErrEpochUnconfirmed，实得 %v", err)
	}
	newGrant, err := auth.ConfirmTransfer(ctx, ownership.ConfirmRequest{ID: tr.ID, Token: tr.Token, By: "region-b"})
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.Fence(ctx, grant.Commit()); !errors.Is(err, ownership.ErrStaleEpoch) {
		t.Fatalf("旧代提交必须 ErrStaleEpoch，实得 %v", err)
	}
	if err := auth.Fence(ctx, newGrant.Commit()); err != nil {
		t.Fatalf("新权威提交应放行: %v", err)
	}
}

// runOwnershipLateCommitRejected 分区双主：旧区域保留旧代次，确认后其一切
// 提交被拒（不是「尽量拒」）；新区域放行。
func runOwnershipLateCommitRejected(t *testing.T) {
	ctx := context.Background()
	auth := newFaultAuthority(t)
	grantA, err := auth.Owner(ctx, "d-1")
	if err != nil {
		t.Fatal(err)
	}
	tr, err := auth.BeginTransfer(ctx, ownership.TransferRequest{
		Domain: "d-1", From: "region-a", Token: grantA.Token, To: "region-b",
	})
	if err != nil {
		t.Fatal(err)
	}
	grantB, err := auth.ConfirmTransfer(ctx, ownership.ConfirmRequest{ID: tr.ID, Token: tr.Token, By: "region-b"})
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.Fence(ctx, grantB.Commit()); err != nil {
		t.Fatalf("新权威提交应放行: %v", err)
	}
	if err := auth.Fence(ctx, grantA.Commit()); !errors.Is(err, ownership.ErrStaleEpoch) {
		t.Fatalf("分区旧区域的提交必须 ErrStaleEpoch，实得 %v", err)
	}
}

// —— 远程执行体（runner）行 ——

// runRunnerGenerationFencing 执行权转移的栅栏语义：direct 判定必须带
// RequiresFence；旧代提交经权威栅栏必拒、新代放行（判定面 × 权威栅栏组合）。
func runRunnerGenerationFencing(t *testing.T) {
	ctx := context.Background()
	auth := newFaultAuthority(t)
	grant, err := auth.Owner(ctx, "d-1")
	if err != nil {
		t.Fatal(err)
	}
	in := baseRunnerTransfer()
	in.OldEpoch = uint64(grant.Epoch)
	in.Heartbeat = runner.HeartbeatAlive
	in.Effects = runner.EffectsNone
	d, err := runner.PlanTransfer(in)
	if err != nil {
		t.Fatal(err)
	}
	if d.Action != runner.TransferDirect || !d.RequiresFence {
		t.Fatalf("存活执行体的转移必须 direct+fence（实得 %+v）", d)
	}
	// 栅栏落地：确认换代后旧代必拒、新代放行。
	tr, err := auth.BeginTransfer(ctx, ownership.TransferRequest{
		Domain: "d-1", From: grant.Region, Token: grant.Token, To: "region-b",
	})
	if err != nil {
		t.Fatal(err)
	}
	newGrant, err := auth.ConfirmTransfer(ctx, ownership.ConfirmRequest{ID: tr.ID, Token: tr.Token, By: "region-b"})
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.Fence(ctx, grant.Commit()); !errors.Is(err, ownership.ErrStaleEpoch) {
		t.Fatalf("旧代提交必须被栅栏拒，实得 %v", err)
	}
	if err := auth.Fence(ctx, newGrant.Commit()); err != nil {
		t.Fatalf("新代提交应放行: %v", err)
	}
}
