// cross_takeover_test.go —— 机制交叉用例：接管 ×（迟到提交 / SOP 失效传播）
// （issue #632）。两组最贵的并发形态：旧持有者的提交/判定与接管换代并发时，
// 栅栏与代次绑定必须让「只有一代」成立。

package faultmatrix

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/artifact"
	"github.com/yi-nology/goagent-kernel/sop"
	"github.com/yi-nology/goagent-kernel/taskboard"
	"github.com/yi-nology/goagent-kernel/tenant"
)

// TestFaultTakeoverVsLateCommitFencedSingleWinner 接管 × 副作用提交：
// 旧持有者的提交与接管方（新令牌）的提交并发时，令牌栅栏必须保证恰好一方
// 生效——旧令牌无论如何交错都被拒（资格在接管时刻终止），新令牌恰好一次
// 收场。这正是「双终态提交」的交叉形态：两边都想写终态，栅栏只放一个。
func TestFaultTakeoverVsLateCommitFencedSingleWinner(t *testing.T) {
	ctx := tenant.WithContext(context.Background(), tenant.Context{Tenant: "tenant-a"})
	clock := newFakeClock()
	board := newBoardWithClock(t, clock)

	for i := range 20 {
		id := taskboard.TaskID(fmt.Sprintf("cross-takeover-%02d", i))
		board.Seed(taskboard.Task{ID: id, State: taskboard.StateOpen})
		claimedA, err := board.Claim(ctx, id, "worker-a", taskboard.ClaimRequest{TTL: time.Minute})
		if err != nil {
			t.Fatalf("第 %d 轮 A 认领失败: %v", i, err)
		}
		clock.Advance(2 * time.Minute) // 越过 TTL：进入接管窗口
		claimedB, err := board.Claim(ctx, id, "worker-b", taskboard.ClaimRequest{TTL: time.Minute})
		if err != nil {
			t.Fatalf("第 %d 轮 B 接管失败: %v", i, err)
		}
		if claimedB.Lease.Token == claimedA.Lease.Token {
			t.Fatalf("第 %d 轮接管未换令牌（代次未推进）", i)
		}

		start := make(chan struct{})
		errs := make(chan error, 2)
		go func() {
			<-start
			errs <- board.Complete(ctx, id, claimedA.Lease.Token) // 旧持有者迟到提交
		}()
		go func() {
			<-start
			errs <- board.Complete(ctx, id, claimedB.Lease.Token) // 接管方栅栏提交
		}()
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
				t.Fatalf("第 %d 轮败者必须是可观测的栅栏拒绝（实得 %v）", i, err)
			}
		}
		if winners != 1 || losers != 1 {
			t.Fatalf("第 %d 轮双终态提交必须恰好一方生效（winners=%d losers=%d）", i, winners, losers)
		}
		tasks, err := board.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if tasks[0].State != taskboard.StateDone || tasks[0].Owner != "" {
			t.Fatalf("第 %d 轮终态后必须是干净的 done（实得 %+v）", i, tasks[0])
		}
	}
}

// TestFaultTakeoverVsSOPInvalidateFailClosed 接管 × SOP 失效传播：
// 步骤换代（接管方 BeginAttempt 推进尝试号）落定后，旧世界的三个判定必须
// 全部 fail-closed，而换代前的同一判定必须合法——换代边界两侧都可分辨：
//
//   - 绑定旧尝试号的审批：换代前通过、换代后 ErrApprovalStale；
//   - 旧尝试的迟到结果：换代后 ErrStaleAttempt；
//   - 绑定旧版本的失效传播判定：换代后 ErrVersionMismatch（重跑授权绑定
//     旧版本不 fail-closed 就会拿 v1 的授权去重跑 v2 的流程）。
//
// 注：RunState 是值语义、三个判定是纯函数——真实并发面在宿主的状态存储
// （谁先落库换代）；本格钉的是**换代边界两侧判定的一致性**，宿主接错了
// 顺序时这三个方向就是兜底防线。
func TestFaultTakeoverVsSOPInvalidateFailClosed(t *testing.T) {
	v1, err := sop.NewVersion("cross-def", "v1", []sop.Step{
		{ID: "gate", Kind: sop.KindHumanGate, Isolated: true},
	})
	if err != nil {
		t.Fatalf("构造 v1 失败: %v", err)
	}
	v2, err := sop.NewVersion("cross-def", "v2", []sop.Step{
		{ID: "gate", Kind: sop.KindHumanGate, Isolated: true},
		{ID: "extra", Kind: sop.KindScript, DependsOn: []sop.StepID{"gate"}},
	})
	if err != nil {
		t.Fatalf("构造 v2 失败: %v", err)
	}

	for i := range 20 {
		state, err := sop.NewRunState(v1, fmt.Sprintf("run-cross-%02d", i))
		if err != nil {
			t.Fatalf("第 %d 轮构造运行态失败: %v", i, err)
		}
		state, err = state.BeginAttempt(v1, "gate", 1) // 首次尝试：尝试号从 1 起（0 不是一次真实尝试）
		if err != nil {
			t.Fatalf("第 %d 轮首次尝试登记失败: %v", i, err)
		}
		binding := sop.ApprovalBinding{
			Gate:    "gate",
			Attempt: state.AttemptOf("gate"),
			Input:   gateDigest(t, v1),
		}
		// 换代前：同一绑定合法（对照窗口——没有它，stale 判定可能是「从来就不认」）。
		if err := sop.CheckApproval(v1, state, binding, nil); err != nil {
			t.Fatalf("第 %d 轮换代前审批应合法: %v", i, err)
		}

		// 接管换代：尝试号推进。
		next, err := state.BeginAttempt(v1, "gate", state.AttemptOf("gate")+1)
		if err != nil {
			t.Fatalf("第 %d 轮换代应成功: %v", i, err)
		}

		// 换代后：旧世界三判定全部 fail-closed。
		if err := sop.CheckApproval(v1, next, binding, nil); !errors.Is(err, sop.ErrApprovalStale) {
			t.Fatalf("第 %d 轮绑定旧尝试的审批必须 ErrApprovalStale，实得 %v", i, err)
		}
		if err := next.AcceptResult("gate", binding.Attempt); !errors.Is(err, sop.ErrStaleAttempt) {
			t.Fatalf("第 %d 轮旧尝试的迟到结果必须 ErrStaleAttempt，实得 %v", i, err)
		}
		if _, _, err := sop.Invalidate(v2, next, nil, sop.InvalidateOptions{}); !errors.Is(err, sop.ErrVersionMismatch) {
			t.Fatalf("第 %d 轮换代后对旧版本的失效传播判定必须 ErrVersionMismatch，实得 %v", i, err)
		}
		// 新代次仍然可判定：对 v2 无效（对照——fail-closed 不是「全拒」）。
		if err := next.AcceptResult("gate", next.AttemptOf("gate")); err != nil {
			t.Fatalf("第 %d 轮新尝试的结果应可接受: %v", i, err)
		}
	}
}

// gateDigest 计算 gate 的当前输入集摘要（无输入引用 = 空集）。
// 缺了它 CheckApproval 会先撞输入摘要不符，盖过我们要判的尝试号维度。
func gateDigest(t *testing.T, v *sop.Version) artifact.Digest {
	t.Helper()
	d, err := sop.InputDigest(v, "gate", nil)
	if err != nil {
		t.Fatalf("计算 Gate 输入摘要失败: %v", err)
	}
	return d
}
