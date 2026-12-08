// ownership_interleave_test.go —— 执行模型 × 所有权语义矩阵的三组
// **交错场景**执行体（issue #631）：交接中换代 / 权威未确认时旧区域接管
// / 远程执行体转移后回执迟到。跨包 Test 不可 import，场景用同一批生产
// 判据面（handoff Desk / ownership Authority / taskboard Board /
// runner PlanTransfer）组合出该格要判的语义。

package faultmatrix

import (
	"context"
	"testing"
	"time"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/handoff"
	"github.com/yi-nology/goagent-kernel/ownership"
	"github.com/yi-nology/goagent-kernel/runner"
	"github.com/yi-nology/goagent-kernel/taskboard"
	"github.com/yi-nology/goagent-kernel/tenant"
)

// —— 交错行（三组跨模型组合）——

// runHandoffDuringOwnershipTransfer 交接中换代：交接单在途时权威完成换代，
// 交接单凭**自己的**凭据与代次继续有效（两套代次各自独立——权威换代不得
// 撕掉在途交接），回执照常送达；重复回执必拒。
func runHandoffDuringOwnershipTransfer(t *testing.T) {
	ctx := context.Background()
	desk := newFaultDesk(t)
	auth := newFaultAuthority(t)

	ticket := offerFaultTicket(t, desk, "om-xgen")
	handle, err := desk.Take(ctx, ticket.Key, "agent-dst")
	if err != nil {
		t.Fatal(err)
	}

	// 换代完成（交接单在途期间）。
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
	newGrant, err := auth.ConfirmTransfer(ctx, ownership.ConfirmRequest{ID: tr.ID, Token: tr.Token, By: "region-b"})
	if err != nil {
		t.Fatal(err)
	}
	_ = newGrant

	// 在途交接不受影响：回执照常落地（凭据是交接单的，不是权威的）。
	if err := desk.Reply(ctx, ticket.Key, handle.Token, handoff.Receipt{
		Status: handoff.ReceiptCompleted, Summary: "换代后的回执照常送达",
	}); err != nil {
		t.Fatalf("权威换代不得撕掉在途交接的回执: %v", err)
	}
	deliveries, err := desk.Deliveries(ctx, "src-inbox")
	if err != nil || len(deliveries) != 1 {
		t.Fatalf("回执必须送达（%d 份，err=%v）", len(deliveries), err)
	}
	if err := desk.Reply(ctx, ticket.Key, handle.Token, handoff.Receipt{
		Status: handoff.ReceiptCompleted, Summary: "重复回执",
	}); !errors.Is(err, handoff.ErrAlreadySettled) {
		t.Fatalf("重复回执必须 ErrAlreadySettled，实得 %v", err)
	}
}

// runWorkerTakeoverUnderPendingOwnership 权威未确认时旧区域租约接管并提交：
// worker 域的接管照常发生（board 判定），旧区域的栅栏提交在提案期间放行
// （提案不剥夺现任权威），确认落定后同一提交立即转 StaleEpoch——
// 「接管提交的合法性」由权威换代边界划线。
func runWorkerTakeoverUnderPendingOwnership(t *testing.T) {
	ctx := tenant.WithContext(context.Background(), tenant.Context{Tenant: "tenant-a"})
	clock := newFakeClock()
	board := newBoardWithClock(t, clock)
	auth := newFaultAuthority(t)

	id := taskboard.TaskID("om-pending-takeover")
	board.Seed(taskboard.Task{ID: id, State: taskboard.StateOpen})
	if _, err := board.Claim(ctx, id, "worker-a", taskboard.ClaimRequest{TTL: time.Minute}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(2 * time.Minute)
	claimedB, err := board.Claim(ctx, id, "worker-b", taskboard.ClaimRequest{TTL: time.Minute}) // 接管
	if err != nil {
		t.Fatal(err)
	}

	// 权威提案未确认：旧区域（region-a）仍是现任权威。
	grantA, err := auth.Owner(ctx, "d-1")
	if err != nil {
		t.Fatal(err)
	}
	tr, err := auth.BeginTransfer(ctx, ownership.TransferRequest{
		Domain: "d-1", From: grantA.Region, Token: grantA.Token, To: "region-b",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 接管方的提交在提案期间经旧区域栅栏：放行（现任权威未换代）。
	if err := auth.Fence(ctx, grantA.Commit()); err != nil {
		t.Fatalf("提案期间接管方凭现任权威提交应放行: %v", err)
	}
	if err := board.Complete(ctx, id, claimedB.Lease.Token); err != nil {
		t.Fatalf("接管方栅栏提交应成功: %v", err)
	}

	// 权威确认落定：同一份旧区域提交立即转 StaleEpoch——「还合法」的窗口
	// 以确认为界，不是以提案为界。
	if _, err := auth.ConfirmTransfer(ctx, ownership.ConfirmRequest{ID: tr.ID, Token: tr.Token, By: "region-b"}); err != nil {
		t.Fatal(err)
	}
	if err := auth.Fence(ctx, grantA.Commit()); !errors.Is(err, ownership.ErrStaleEpoch) {
		t.Fatalf("确认后旧区域提交必须 ErrStaleEpoch，实得 %v", err)
	}
}

// runHandoffReceiptAfterRunnerTransfer 远程执行体转移后回执迟到：执行权
// 已转移到新执行体，交给**旧执行体**的交接单回执仍按交接单自己的寻址与
// 凭据落地（执行权改写不了交接单），新执行体领取旧单必拒（ErrNotAddressee），
// 重复回执必拒（ErrAlreadySettled）。
func runHandoffReceiptAfterRunnerTransfer(t *testing.T) {
	ctx := context.Background()
	desk := newFaultDesk(t)

	// 交给旧执行体的交接单：To 寻址 runner-old。
	ticket, err := desk.Offer(ctx, handoff.Ticket{
		Key: "om-runner-receipt", From: "orchestrator", To: "runner-old",
		Payload: []byte("p"), ReplyTo: "orchestrator-inbox", TTL: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	handle, err := desk.Take(ctx, ticket.Key, "runner-old")
	if err != nil {
		t.Fatal(err)
	}

	// 执行权转移判定（直接转移 + 栅栏——纯判定面）。
	in := baseRunnerTransfer()
	in.Heartbeat = runner.HeartbeatAlive
	in.Effects = runner.EffectsNone
	d, err := runner.PlanTransfer(in)
	if err != nil {
		t.Fatal(err)
	}
	if d.Action != runner.TransferDirect || !d.RequiresFence {
		t.Fatalf("前置不成立：转移应为 direct+fence（实得 %+v）", d)
	}

	// 新执行体不能凭转移领走寻址给旧执行体的交接单（在未领取的新单上验证
	// 寻址绑定；已领取的单撞 ErrTaken、终态单撞 ErrAlreadySettled——同样 fail-closed）。
	fresh, err := desk.Offer(ctx, handoff.Ticket{
		Key: "om-runner-receipt-2", From: "orchestrator", To: "runner-old",
		Payload: []byte("p"), ReplyTo: "orchestrator-inbox", TTL: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := desk.Take(ctx, fresh.Key, "runner-new"); !errors.Is(err, handoff.ErrNotAddressee) {
		t.Fatalf("新执行体领取寻址给旧执行体的交接单必须 ErrNotAddressee，实得 %v", err)
	}
	// 旧执行体的迟到回执仍落地（交接单寻址不随执行权转移改写）。
	if err := desk.Reply(ctx, ticket.Key, handle.Token, handoff.Receipt{
		Status: handoff.ReceiptCompleted, Summary: "转移后旧执行体交回结果",
	}); err != nil {
		t.Fatalf("执行权转移不得吞掉旧执行体的回执: %v", err)
	}
	// 重复回执必拒：终态只结算一次。
	if err := desk.Reply(ctx, ticket.Key, handle.Token, handoff.Receipt{
		Status: handoff.ReceiptCompleted, Summary: "重复回执",
	}); !errors.Is(err, handoff.ErrAlreadySettled) {
		t.Fatalf("重复回执必须 ErrAlreadySettled，实得 %v", err)
	}
}

// —— 场景共用夹具（合成数据）——

// faultDesk 手动时钟的交接台（所有权矩阵场景共用）。
type faultDesk struct {
	*handoff.Desk
	advance func(time.Duration)
}

func newFaultDesk(t *testing.T) *faultDesk {
	t.Helper()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tick := func() time.Time { return now }
	ledger := handoff.NewMemoryLedger(handoff.WithLedgerClock(tick))
	desk := handoff.NewDesk(ledger, handoff.WithClock(tick))
	return &faultDesk{Desk: desk, advance: func(d time.Duration) { now = now.Add(d) }}
}

// offerFaultTicket 发一张默认交接单（To: agent-dst，回执地址 src-inbox）。
func offerFaultTicket(t *testing.T, desk *faultDesk, key string) handoff.Ticket {
	t.Helper()
	got, err := desk.Offer(context.Background(), handoff.Ticket{
		Key: handoff.Key(key), From: "agent-src", To: "agent-dst",
		Payload: []byte("p"), ReplyTo: "src-inbox", TTL: time.Minute,
	})
	if err != nil {
		t.Fatalf("交接失败: %v", err)
	}
	return got
}

// newFaultAuthority 两域两区域的共享权威（与 ownershiptest 套件同拓扑）。
func newFaultAuthority(t *testing.T) ownership.Authority {
	t.Helper()
	a, err := ownership.NewMemoryAuthority(ownership.RegionMap{"d-1": "region-a", "d-2": "region-b"})
	if err != nil {
		t.Fatalf("构造权威失败: %v", err)
	}
	return a
}
