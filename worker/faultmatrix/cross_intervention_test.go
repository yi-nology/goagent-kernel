// cross_intervention_test.go —— 机制交叉用例：控制面介入 ×（续期 / 第二次介入）
// （issue #632）。controlrace 此前只有「介入 vs 完成」一对；介入 vs 续期与
// 双介入并发各自带出不同的败者形态，此前零用例。
//
// 骨架与 controlrace_test.go 同源：start-channel + 两 goroutine + 权威任务板
// 同账（issue #268）+ 恰好一方生效 + 终态形状判据。确定性靠机制栅栏保证，
// 不靠时序去撞。

package faultmatrix

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/controlplane"
	"github.com/yi-nology/goagent-kernel/coord"
	"github.com/yi-nology/goagent-kernel/taskboard"
	"github.com/yi-nology/goagent-kernel/tenant"
)

// crossBoard 交叉用例共用的权威任务板装配（与 controlrace 同构）。
func crossBoard(t *testing.T) (*coord.BoardAdapter, *controlplane.StorePlane, context.Context) {
	t.Helper()
	ctx := tenant.WithContext(context.Background(), tenant.Context{Tenant: "tenant-a"})
	board, err := coord.NewBoardAdapter(coord.NewMemoryBackend())
	if err != nil {
		t.Fatalf("装配权威任务板失败: %v", err)
	}
	aud := &controlplane.MemAuditor{}
	store := controlplane.NewMemStore(aud)
	plane, err := controlplane.NewAuthoritativeStorePlane(store, aud, board, nil)
	if err != nil {
		t.Fatalf("装配权威控制面失败: %v", err)
	}
	return board, plane, ctx
}

// TestFaultInterventionVsRenewal 介入 vs 续期：控制面强制释放与 worker 续期
// 并发。这对**不是互斥胜者**——续期不换令牌，续期先落只是延长了一个随后
// 被放掉的租约（无害）；真实不变量有两条：
//  1. 强释最终必胜（续期不使令牌失效，强释的 CAS 重试不会被续期拖垮）；
//  2. 续期不得在强释后复活（资格在介入时刻终止）——终态必须是干净 open，
//     且不存在「续期成功却停在 claimed」的收场。
func TestFaultInterventionVsRenewal(t *testing.T) {
	board, plane, ctx := crossBoard(t)

	for i := range 20 {
		id := taskboard.TaskID(fmt.Sprintf("cross-renew-%02d", i))
		board.Seed(taskboard.Task{ID: id, State: taskboard.StateOpen})
		claimed, err := board.Claim(ctx, id, "worker-a", taskboard.ClaimRequest{TTL: time.Minute})
		if err != nil {
			t.Fatalf("第 %d 轮认领失败: %v", i, err)
		}

		start := make(chan struct{})
		releaseErrs := make(chan error, 1)
		renewErrs := make(chan error, 1)
		go func() {
			<-start
			releaseErrs <- plane.ForceRelease(ctx, controlplane.ForceRelease{
				TaskID: id, Operator: "op-1", Basis: "交叉判据：介入 vs 续期",
			})
		}()
		go func() {
			<-start
			_, errR := board.Renew(ctx, id, claimed.Lease.Token, taskboard.ClaimRequest{TTL: 2 * time.Minute})
			renewErrs <- errR
		}()
		close(start)

		releaseErr := <-releaseErrs
		renewErr := <-renewErrs
		if releaseErr != nil {
			// 续期不换令牌 ⇒ 强释的 CAS 重试没有可被拖垮的理由；强释失败
			// 只能是基础设施错误，不得静默。
			t.Fatalf("第 %d 轮强释必须最终生效，实得 %v", i, releaseErr)
		}
		switch {
		case renewErr == nil:
			// 续期先于强释落库：合法（延长了一个随后被放掉的租约）。
		case errors.Is(renewErr, taskboard.ErrLeaseLost), errors.Is(renewErr, taskboard.ErrNotFound):
			// 续期在强释之后到达：被栅栏拒绝，败者路径可观测。
		default:
			t.Fatalf("第 %d 轮续期的失败形态不可辨认: %v", i, renewErr)
		}

		tasks, err := board.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var got *taskboard.Task
		for j := range tasks {
			if tasks[j].ID == id {
				got = &tasks[j]
				break
			}
		}
		// 「续期不得在强释后复活」的可观测形态：终态必须是干净 open——
		// 若续期成功能顶掉强释，这里就会停在 claimed。
		if got.State != taskboard.StateOpen || got.Owner != "" || got.Lease.Token != "" {
			t.Fatalf("第 %d 轮终态必须是干净 open（续期不得复活已被介入的租约），实得 %+v", i, got)
		}
	}
}

// TestFaultDoubleInterventionSingleWinner 双介入并发：同一任务两次强制释放，
// 只允许一次有效转换——第二次必撞「不在认领态」（controlplane/authority.go
// 自述：第二遍必撞 ErrLeaseLost），终态唯一且干净。
func TestFaultDoubleInterventionSingleWinner(t *testing.T) {
	board, plane, ctx := crossBoard(t)

	for i := range 20 {
		id := taskboard.TaskID(fmt.Sprintf("cross-double-%02d", i))
		board.Seed(taskboard.Task{ID: id, State: taskboard.StateOpen})
		if _, err := board.Claim(ctx, id, "worker-a", taskboard.ClaimRequest{TTL: time.Minute}); err != nil {
			t.Fatalf("第 %d 轮认领失败: %v", i, err)
		}

		start := make(chan struct{})
		errs := make(chan error, 2)
		for op := range 2 {
			go func(op int) {
				<-start
				errs <- plane.ForceRelease(ctx, controlplane.ForceRelease{
					TaskID:   id,
					Operator: "op-" + fmt.Sprintf("%d", op+1),
					Basis:    "交叉判据：双介入并发",
				})
			}(op)
		}
		close(start)

		winners, losers := 0, 0
		for range 2 {
			err := <-errs
			switch {
			case err == nil:
				winners++
			case errors.Is(err, taskboard.ErrLeaseLost), errors.Is(err, taskboard.ErrNotFound):
				losers++
			default:
				t.Fatalf("第 %d 轮败者必须是可观测的拒绝（实得 %v）", i, err)
			}
		}
		// 双介入的收场只允许两种形态：恰好一胜一败（各抢各的 CAS），
		// 或两胜但第二次是幂等空转——后者在当前实现里不存在（第二遍必撞），
		// 真出现「两胜」说明状态被改写两次，必须红。
		if winners == 2 {
			t.Fatalf("第 %d 轮双介入双双成功——任务被有效转换两次", i)
		}
		if winners != 1 || losers != 1 {
			t.Fatalf("第 %d 轮双介入收场异常（winners=%d losers=%d）", i, winners, losers)
		}

		tasks, err := board.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var got *taskboard.Task
		for j := range tasks {
			if tasks[j].ID == id {
				got = &tasks[j]
				break
			}
		}
		if got.State != taskboard.StateOpen || got.Owner != "" || got.Lease.Token != "" {
			t.Fatalf("第 %d 轮双介入后必须是干净的 open 态（实得 %+v）", i, got)
		}
	}
}
