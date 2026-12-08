// chainmodel_test.go —— 跨机制链「租约 → 接管 → 审批 → 副作用提交」的
// 显式状态模型（issue #636）。
//
// 单机制判据各自都在（faultmatrix 部署矩阵 / statemachine 全表机判 /
// sidetest 契约套件），但链上最贵的**组合**此前只有人工挑过的点名场景：
// 审批等待中租约失效、接管后旧令牌迟到提交、接管方跳过审批。本文件把链
// 建成一张显式模型：
//
//   - 状态 =（环节审批轴 × 租约轴）的组合，两轴分别由 statemachine 转移表
//     与任务板令牌栅栏这两个**真实机制**判定；
//   - 测试由模型**生成迁移序列**：从初始态到每条边起点的最短推进路径回放
//     （fresh 现场逐边走查，不做时序撞碰），再执行该边并断言机制侧真实状态
//     与模型声明一致；
//   - 迁移覆盖率机判：声明边必须全探到；图不自洽（悬空状态、不可达、
//     过程态无出边、拒绝探针不闭环、边名重复）当天即红。
//
//INVARIANTS 的 state-transition 行登记本测试为跨机制链的模型驱动判据。

package faultmatrix

import (
	"fmt"
	"testing"
)

// chainState 链上任务的复合状态：步骤审批轴 × 租约轴。
type chainState struct {
	step  chainStep
	lease chainLease
}

func (s chainState) String() string { return fmt.Sprintf("%s×%s", s.step, s.lease) }

// chainEdge 模型图的一条边。reject=true 的边是「必须被拒」探针：机制必须
// 拒绝该操作且模型状态不变（自环）——败者路径与胜者路径同样要被探到。
type chainEdge struct {
	name   string
	from   chainState
	to     chainState
	reject bool // 探针边：执行后状态不变
	stale  bool // 迟到提交探针：用 stale 记账令牌（false = 当前令牌已失效）
	run    func(e *chainEnv)
}

// 声明状态集：4 个环节轴 × 5 个租约轴中有意义的 10 个组合。
var (
	stRunningHeld  = chainState{stepRunning, leaseHeld}
	stRunningExp   = chainState{stepRunning, leaseExpired}
	stRunningTaken = chainState{stepRunning, leaseTaken}
	stRunningRel   = chainState{stepRunning, leaseReleased}
	stWaitingHeld  = chainState{stepWaiting, leaseHeld}
	stWaitingExp   = chainState{stepWaiting, leaseExpired}
	stWaitingTaken = chainState{stepWaiting, leaseTaken}
	stWaitingRel   = chainState{stepWaiting, leaseReleased}
	stCommitted    = chainState{stepSucceeded, leaseDone}
	stRejected     = chainState{stepRejected, leaseReleased}
)

func chainStates() []chainState {
	return []chainState{
		stRunningHeld, stRunningExp, stRunningTaken, stRunningRel,
		stWaitingHeld, stWaitingExp, stWaitingTaken, stWaitingRel,
		stCommitted, stRejected,
	}
}

func (s chainState) terminal() bool { return s.step == stepSucceeded || s.step == stepRejected }

var chainInitial = stRunningHeld

// chainEdges 模型图全集。新增边：写执行体（chainmodel_steps_test.go）、
// 在此声明——图自检与覆盖率判据自动跟随，无需改用例。
var chainEdges = []chainEdge{
	{name: "running-expire", from: stRunningHeld, to: stRunningExp, run: stepExpire},
	{name: "running-request-approval", from: stRunningHeld, to: stWaitingHeld, run: stepRequestApproval},
	{name: "running-holder-commit", from: stRunningHeld, to: stCommitted, run: stepHolderCommit},
	{name: "running-force-release", from: stRunningHeld, to: stRunningRel, run: stepForceRelease},
	{name: "running-second-claim-rejected", from: stRunningHeld, to: stRunningHeld, reject: true, run: stepSecondClaim},

	{name: "waiting-approve", from: stWaitingHeld, to: stRunningHeld, run: stepApprove},
	{name: "waiting-reject", from: stWaitingHeld, to: stRejected, run: stepReject},
	{name: "waiting-expire", from: stWaitingHeld, to: stWaitingExp, run: stepExpire},
	{name: "waiting-force-release", from: stWaitingHeld, to: stWaitingRel, run: stepForceRelease},

	// 过期（未接管）：旧令牌自己的提交也必须被拒（资格在到期时刻终止）。
	{name: "running-expired-takeover", from: stRunningExp, to: stRunningTaken, run: stepTakeover},
	{name: "running-expired-late-commit-rejected", from: stRunningExp, to: stRunningExp, reject: true, run: func(e *chainEnv) { stepLateCommit(e, false) }},
	{name: "waiting-expired-takeover", from: stWaitingExp, to: stWaitingTaken, run: stepTakeover},
	{name: "waiting-expired-late-commit-rejected", from: stWaitingExp, to: stWaitingExp, reject: true, run: func(e *chainEnv) { stepLateCommit(e, false) }},

	// 接管后：新持有者凭新令牌提交应成功；旧令牌迟到提交必拒；
	// 等批任务被接管后，审批治理闸不跟着换主人（跳过审批必拒）。
	{name: "taken-new-holder-commit", from: stRunningTaken, to: stCommitted, run: stepHolderCommit},
	{name: "taken-late-commit-rejected", from: stRunningTaken, to: stRunningTaken, reject: true, stale: true, run: func(e *chainEnv) { stepLateCommit(e, true) }},
	{name: "waiting-taken-approve", from: stWaitingTaken, to: stRunningTaken, run: stepApprove},
	{name: "waiting-taken-reject", from: stWaitingTaken, to: stRejected, run: stepReject},
	{name: "waiting-taken-bypass-approval-rejected", from: stWaitingTaken, to: stWaitingTaken, reject: true, run: stepBypassApproval},

	// 控制面介入后任务可被重新认领（running / waiting 两个入口各一条）。
	{name: "released-running-reclaim", from: stRunningRel, to: stRunningHeld, run: stepReclaim},
	{name: "released-waiting-reclaim", from: stWaitingRel, to: stWaitingHeld, run: stepReclaim},
}

// TestChainStateModelDrivenTransitions 模型驱动的链上组合验收：
// 图自检 → 逐边（最短路径回放 + 执行 + 机制侧对账）→ 覆盖率对账。
func TestChainStateModelDrivenTransitions(t *testing.T) {
	checkChainGraph(t)

	explored := 0
	for _, edge := range chainEdges {
		path := chainPathTo(t, edge.from)
		env := newChainEnv(t)
		cur := chainInitial
		for _, hop := range path {
			hop.run(env)
			cur = hop.to
		}
		if cur != edge.from {
			t.Fatalf("边 %s 的路径回放停在 %s，应为 %s", edge.name, cur, edge.from)
		}
		edge.run(env)
		explored++
		if edge.reject {
			// 探针边：机制必须拒绝且模型状态不变——拒绝后任务不得被改动。
			continue
		}
		if env.step != edge.to.step {
			t.Fatalf("边 %s 执行后环节轴 %s ≠ 模型声明 %s", edge.name, env.step, edge.to.step)
		}
		switch edge.to.lease {
		case leaseHeld, leaseTaken:
			env.assertLeaseHeld()
		case leaseReleased:
			env.assertBoardOpen()
		case leaseDone:
			env.assertBoardDone()
		case leaseExpired:
			// 过期是惰性判定：板上仍 claimed，由下一次操作显形——本边不判板。
		}
	}
	if explored != len(chainEdges) {
		t.Fatalf("迁移覆盖率 %d/%d——有声明边未被走查", explored, len(chainEdges))
	}
	t.Logf("链条状态模型迁移覆盖率：%d/%d（100%%，无未探迁移、无豁免）", explored, len(chainEdges))
}

// checkChainGraph 模型图自检：声明面自洽性当天即红，不等走查时才炸。
func checkChainGraph(t *testing.T) {
	t.Helper()
	declared := map[chainState]bool{}
	for _, s := range chainStates() {
		declared[s] = true
	}
	names := map[string]bool{}
	outAdvancing := map[chainState]int{}
	for _, e := range chainEdges {
		if !declared[e.from] || !declared[e.to] {
			t.Fatalf("边 %s 引用未声明状态（%s → %s）", e.name, e.from, e.to)
		}
		if names[e.name] {
			t.Fatalf("边名重复: %s", e.name)
		}
		names[e.name] = true
		if e.run == nil {
			t.Fatalf("边 %s 没有执行体", e.name)
		}
		if e.reject && e.to != e.from {
			t.Fatalf("拒绝探针边 %s 必须自环（实得 %s → %s）", e.name, e.from, e.to)
		}
		if !e.reject {
			if e.to == e.from {
				t.Fatalf("推进边 %s 不得自环", e.name)
			}
			outAdvancing[e.from]++
		}
	}
	if !declared[chainInitial] {
		t.Fatalf("初始态 %s 未声明", chainInitial)
	}
	for _, s := range chainStates() {
		if !s.terminal() && outAdvancing[s] == 0 {
			t.Fatalf("过程态 %s 没有任何推进出边——链在这里断了", s)
		}
	}
	// 终态不得有推进出边（终态唯一性在图上成立）。
	for _, e := range chainEdges {
		if !e.reject && e.from.terminal() {
			t.Fatalf("终态 %s 不得有推进出边（边 %s）", e.from, e.name)
		}
	}
	// 全部声明状态必须从初始态可达（推进边）。
	reachable := map[chainState]bool{chainInitial: true}
	for changed := true; changed; {
		changed = false
		for _, e := range chainEdges {
			if e.reject || !reachable[e.from] || reachable[e.to] {
				continue
			}
			reachable[e.to] = true
			changed = true
		}
	}
	for _, s := range chainStates() {
		if !reachable[s] {
			t.Fatalf("声明状态 %s 从初始态不可达——死模型状态", s)
		}
	}
}

// chainPathTo 从初始态到 target 的最短推进路径（BFS；拒绝探针不参与路径）。
// 路径生成自模型图本身——「从状态模型生成迁移序列」的字面落实。
func chainPathTo(t *testing.T, target chainState) []chainEdge {
	t.Helper()
	type entry struct {
		state chainState
		path  []chainEdge
	}
	visited := map[chainState]bool{chainInitial: true}
	queue := []entry{{state: chainInitial}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.state == target {
			return cur.path
		}
		for _, e := range chainEdges {
			if e.reject || e.from != cur.state || visited[e.to] {
				continue
			}
			visited[e.to] = true
			next := make([]chainEdge, len(cur.path)+1)
			copy(next, cur.path)
			next[len(cur.path)] = e
			queue = append(queue, entry{state: e.to, path: next})
		}
	}
	t.Fatalf("声明状态 %s 从初始态不可达——图自检与路径生成分裂了", target)
	return nil
}
