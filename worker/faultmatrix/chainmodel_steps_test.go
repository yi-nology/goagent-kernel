// chainmodel_steps_test.go —— 链条模型每条边的**真实机制执行体**（issue #636）。
//
// 模型的价值取决于边上的不变量是不是真判据：租约轴全部走权威任务板
// （认领 / 接管 / 栅栏提交 / 控制面强制释放），审批腿走 statemachine 的
// 转移判定——模型不 reimplement 任何机制，只把它们的调用次序摆进链里。

package faultmatrix

import (
	"context"
	"testing"
	"time"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/contract"
	"github.com/yi-nology/goagent-kernel/controlplane"
	"github.com/yi-nology/goagent-kernel/coord"
	"github.com/yi-nology/goagent-kernel/statemachine"
	"github.com/yi-nology/goagent-kernel/taskboard"
	"github.com/yi-nology/goagent-kernel/tenant"
)

// chainStep 链上任务的「环节审批轴」——由 statemachine 的转移表判定。
type chainStep int

const (
	stepRunning   chainStep = iota // 执行中（running）
	stepWaiting                    // 审批等待（waiting_approval）
	stepSucceeded                  // 环节成功（终态）
	stepRejected                   // 环节拒绝（终态）
)

func (s chainStep) String() string {
	switch s {
	case stepRunning:
		return "running"
	case stepWaiting:
		return "waiting_approval"
	case stepSucceeded:
		return "succeeded"
	case stepRejected:
		return "rejected"
	default:
		return "?"
	}
}

// chainLease 链上任务的「租约轴」——由任务板的令牌栅栏判定。
type chainLease int

const (
	leaseHeld     chainLease = iota // A/B 持有效租约
	leaseExpired                    // 租约过期、尚未接管
	leaseTaken                      // 已被第二名工作者接管
	leaseReleased                   // 控制面介入后回到 open
	leaseDone                       // 栅栏提交终态
)

func (l chainLease) String() string {
	switch l {
	case leaseHeld:
		return "held"
	case leaseExpired:
		return "expired"
	case leaseTaken:
		return "taken-over"
	case leaseReleased:
		return "released"
	case leaseDone:
		return "committed"
	default:
		return "?"
	}
}

// chainEnv 一次模型走查的现场：权威任务板 + 可推进时钟 + 控制面。
// step 由审批腿事件维护；token/stale 是模型对「当前有效 / 已失效令牌」的记账，
// 与板上真实租约对账（对不上即红）。
type chainEnv struct {
	t     *testing.T
	clock *fakeClock
	board *coord.BoardAdapter
	plane *controlplane.StorePlane
	ctx   context.Context
	id    taskboard.TaskID
	step  chainStep
	token string // 当前有效租约令牌
	stale string // 已失效的旧令牌（迟到提交探针用它）
}

// newChainEnv 初始态 {running, held}：合成任务被 worker-a 认领，TTL 一分钟。
func newChainEnv(t *testing.T) *chainEnv {
	t.Helper()
	clock := newFakeClock()
	board := newBoardWithClock(t, clock)
	aud := &controlplane.MemAuditor{}
	store := controlplane.NewMemStore(aud)
	plane, err := controlplane.NewAuthoritativeStorePlane(store, aud, board, nil)
	if err != nil {
		t.Fatalf("装配权威控制面失败: %v", err)
	}
	env := &chainEnv{
		t:     t,
		clock: clock,
		board: board,
		plane: plane,
		ctx:   tenant.WithContext(context.Background(), tenant.Context{Tenant: "tenant-a"}),
		id:    "chain-model-task",
		step:  stepRunning,
	}
	board.Seed(taskboard.Task{ID: env.id, State: taskboard.StateOpen})
	claimed, err := board.Claim(env.ctx, env.id, "worker-a", taskboard.ClaimRequest{TTL: time.Minute})
	if err != nil {
		t.Fatalf("初始认领失败: %v", err)
	}
	env.token = claimed.Lease.Token
	return env
}

// assertLeaseHeld 板上真实租约必须与模型记账一致：claimed + 同一令牌。
// 模型状态漂了还继续走查，后面每条边都在判空气——先对账再前进。
func (e *chainEnv) assertLeaseHeld() {
	task := e.mustTask()
	if task.State != taskboard.StateClaimed {
		e.t.Fatalf("模型记「持有租约」但板上任务是 %s", task.State)
	}
	if task.Lease.Token != e.token {
		e.t.Fatalf("板上令牌与模型记账不一致（板上 %q ≠ 模型 %q）", task.Lease.Token, e.token)
	}
}

func (e *chainEnv) assertBoardOpen() {
	task := e.mustTask()
	if task.State != taskboard.StateOpen || task.Owner != "" || task.Lease.Token != "" {
		e.t.Fatalf("板上必须是干净的 open 态，实得 %+v", task)
	}
}

func (e *chainEnv) assertBoardDone() {
	task := e.mustTask()
	if task.State != taskboard.StateDone || task.Owner != "" {
		e.t.Fatalf("板上必须是干净的 done 态，实得 %+v", task)
	}
}

func (e *chainEnv) mustTask() taskboard.Task {
	e.t.Helper()
	tasks, err := e.board.List(e.ctx)
	if err != nil {
		e.t.Fatalf("读任务板失败: %v", err)
	}
	for _, task := range tasks {
		if task.ID == e.id {
			return task
		}
	}
	e.t.Fatalf("任务 %s 从板上消失", e.id)
	return taskboard.Task{}
}

// mustStep 环节轴的判定面：statemachine 的转移表（跨包真实判据，不是模型自说自话）。
func mustStep(e *chainEnv, from statemachine.StepStatus, to statemachine.StepStatus) {
	e.t.Helper()
	if err := statemachine.CheckTransition(from, to); err != nil {
		e.t.Fatalf("statemachine 判 %s → %s 应合法: %v", from, to, err)
	}
}

func mustStepIllegal(e *chainEnv, from statemachine.StepStatus, to statemachine.StepStatus) {
	e.t.Helper()
	if err := statemachine.CheckTransition(from, to); !errors.Is(err, statemachine.ErrIllegalTransition) {
		e.t.Fatalf("statemachine 判 %s → %s 必须拒（ErrIllegalTransition），实得 %v", from, to, err)
	}
}

// —— 事件执行体（每条对应模型图里的一条边）——

// stepExpire 推钟越过 TTL：租约过期是惰性判定，下一次操作时显形。
func stepExpire(e *chainEnv) {
	e.clock.Advance(2 * time.Minute)
}

// stepRequestApproval 执行中请求审批：环节轴 running → waiting_approval。
func stepRequestApproval(e *chainEnv) {
	mustStep(e, contract.StatusRunning, contract.StatusWaitingApproval)
	e.step = stepWaiting
}

// stepApprove 审批通过：waiting_approval → approved → running，租约不动。
func stepApprove(e *chainEnv) {
	mustStep(e, contract.StatusWaitingApproval, contract.StatusApproved)
	mustStep(e, contract.StatusApproved, contract.StatusRunning)
	e.step = stepRunning
}

// stepReject 审批拒绝：环节进终态，持有者释放租约（板上回到 open）。
func stepReject(e *chainEnv) {
	mustStep(e, contract.StatusWaitingApproval, contract.StatusRejected)
	e.step = stepRejected
	if err := e.board.Release(e.ctx, e.id, e.token); err != nil {
		e.t.Fatalf("拒绝后释放租约应成功: %v", err)
	}
	e.stale = e.token
	e.token = ""
}

// stepHolderCommit 当前持有者的副作用提交 + 终态提交（栅栏：令牌必须仍是最新代）。
func stepHolderCommit(e *chainEnv) {
	if err := e.board.Complete(e.ctx, e.id, e.token); err != nil {
		e.t.Fatalf("持有者栅栏提交应成功: %v", err)
	}
	mustStep(e, contract.StatusRunning, contract.StatusSucceeded)
	e.step = stepSucceeded
}

// stepForceRelease 控制面强制释放：任务回 open、无残留 owner/令牌，
// 且**被释放的旧令牌此后必须被栅栏拒绝**（介入不只解铃，还要废令牌）。
func stepForceRelease(e *chainEnv) {
	if err := e.plane.ForceRelease(e.ctx, controlplane.ForceRelease{
		TaskID: e.id, Operator: "op-model", Basis: "链条模型介入判据",
	}); err != nil {
		e.t.Fatalf("控制面强制释放应成功: %v", err)
	}
	e.stale = e.token
	e.token = ""
	e.assertBoardOpen()
	if err := e.board.Complete(e.ctx, e.id, e.stale); !isLeaseRejection(err) {
		e.t.Fatalf("被强制释放的旧令牌提交必须被拒，实得 %v", err)
	}
}

// stepTakeover 过期后接管：第二名工作者认领成功、拿到**新**令牌。
func stepTakeover(e *chainEnv) {
	claimed, err := e.board.Claim(e.ctx, e.id, "worker-b", taskboard.ClaimRequest{TTL: time.Minute})
	if err != nil {
		e.t.Fatalf("过期后接管应成功: %v", err)
	}
	if claimed.Lease.Token == e.token {
		e.t.Fatal("接管必须铸造新令牌（代次推进），不得复用旧令牌")
	}
	e.stale = e.token
	e.token = claimed.Lease.Token
}

// stepReclaim 控制面释放后的重新认领：任务可继续被领取（failed/open 非终态语义）。
func stepReclaim(e *chainEnv) {
	claimed, err := e.board.Claim(e.ctx, e.id, "worker-c", taskboard.ClaimRequest{TTL: time.Minute})
	if err != nil {
		e.t.Fatalf("介入后重新认领应成功: %v", err)
	}
	e.token = claimed.Lease.Token
	e.assertLeaseHeld()
}

// stepLateCommit 迟到提交探针：用「不该再有效」的令牌提交，必须被栅栏拒绝。
// 用哪只令牌由边声明（过期未接管 → 当前令牌已失效；已接管 → stale 记账）。
func stepLateCommit(e *chainEnv, stale bool) {
	token := e.token
	if stale {
		token = e.stale
	}
	if err := e.board.Complete(e.ctx, e.id, token); !isLeaseRejection(err) {
		e.t.Fatalf("迟到提交必须被栅栏拒绝（ErrLeaseLost），实得 %v", err)
	}
}

// stepBypassApproval 接管方跳过审批探针：环节轴 waiting_approval → succeeded
// 必须被 statemachine 拒——执行权换了主人，治理闸不跟着换。
func stepBypassApproval(e *chainEnv) {
	mustStepIllegal(e, contract.StatusWaitingApproval, contract.StatusSucceeded)
}

// stepSecondClaim 活租约上的第二次认领探针：必须被拒（唯一持有者），
// 败者拿到可观测的 ErrTaken。
func stepSecondClaim(e *chainEnv) {
	if _, err := e.board.Claim(e.ctx, e.id, "worker-b", taskboard.ClaimRequest{TTL: time.Minute}); !errors.Is(err, taskboard.ErrTaken) {
		e.t.Fatalf("活租约上的第二次认领必须报 ErrTaken，实得 %v", err)
	}
}

// isLeaseRejection 提交/续期路径的败者哨兵：open 态强释后是 ErrNotFound 形态，
// 过期/接管是 ErrLeaseLost——两者都是「被栅栏拒绝」，且任务未被改动。
func isLeaseRejection(err error) bool {
	return errors.Is(err, taskboard.ErrLeaseLost) || errors.Is(err, taskboard.ErrNotFound)
}
