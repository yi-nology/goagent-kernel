// board.go —— 任务板的存储中立接口契约、错误哨兵与不变量问题载体。
//
// 从 taskboard.go 按「任务/状态/租约值模型 vs 存储接口契约与哨兵」拆出：
// 宿主实现存储后端时对照本文件 + renew.go，值模型与纯谓词集中在 taskboard.go。
package taskboard

import (
	"context"

	"github.com/oekit/pkg/errors"
)

// Board 协调面的存储中立契约。
//
// 实现方必须保证：
//
//   - @@Claim@@ **原子**：读-判-写不可分割（并发认领同一任务只能有一个赢家）；
//   - @@Release@@ / @@Complete@@ **只认 token**，且 token 不匹配时报
//     @@ErrLeaseLost@@（不许静默成功——静默成功会让输家以为自己的释放生效了）；
//   - @@Complete@@ 的凭据面是「token + **租约未过期**」（与 @@Renew@@ 同一口径，
//     issue #497）：**资格在到期时刻终止**——租约过期后、尚未被别人接管的
//     那个窗口里，旧持有者若仍能提交终态，终态内容就取决于「谁先提交」而
//     不是「谁有资格提交」。故过期持有者的 Complete 报 @@ErrLeaseLost@@ 且
//     **不做任何修改**（拒绝后任务仍是原状态，可被接管）；
//   - @@Release@@ **只认 token、不判有效期**：归还是自愿放弃、不写终态，
//     过期持有者归还不产生错误结论（它至多让任务回到 open 让别人来领）；
//   - @@List@@ 返回**一致快照**（不是边改边读的流）；
//   - @@List@@ / @@Claim@@ 返回的 @@Task@@ **不得与实现内部共享 Deps 的
//     底层数组**（与 checkpoint.Snapshot.Clone 同款拷贝义务）：Task 含
//     切片字段，按值返回只复制切片头，宿主照契约字面实现时改写返回值元素
//     会改穿存储内部的任务拓扑。实现可用 @@Task.Clone()@@ 收口这一义务。
//
// 支持多租户的实现还必须满足租户条款（见包文档「多租户」）：键按 ctx 的
// 租户作用域生成；他租户任务不可见、不可领、不可收场（一律 ErrNotFound）；
// 声明「必须带租户」时缺租户 fail-closed（tenant.ErrNoContext）。空租户与
// 缺租户不是一回事：前者是默认命名空间（旧布局），后者是拒绝。
type Board interface {
	// List 返回当前全部任务的快照（顺序不要求，判据会排序）。
	List(ctx context.Context) ([]Task, error)
	// Claim 认领一个任务。
	//
	// **令牌由存储铸造**并随返回的 Task 一起给出（Task.Lease.Token 与
	// Task.Lease.Fence 同一次原子操作铸造，Fence 在同一任务上严格递增）；
	// 调用方只给「要多长的租约」（ClaimRequest），不给令牌。
	//
	// 以下情形必须报错而不是「尽力而为」：不存在（ErrNotFound）/
	// 被别人活着持有（ErrTaken）/ 依赖未完成（ErrBlocked）/ 已是终态
	// （ErrTerminal）/ 状态不在词表内（ErrUnknownState）。
	//
	// ErrUnknownState 是**契约义务**，不是某个实现的可选加固：内核读不懂
	// 的状态不得被认领（读不懂 ⇒ 写路径拒绝），否则一条脏状态行会让副作用
	// 照常施加。实现应调用 taskboard.State.Claimable 取这份判据，不要各写
	// 一份（issue #360）。
	Claim(ctx context.Context, id TaskID, agent AgentID, req ClaimRequest) (Task, error)
	// Release 归还认领（凭 token）。
	Release(ctx context.Context, id TaskID, token string) error
	// Complete 标记完成（凭 token；且租约未过期）。
	//
	// 凭据面 = token + **租约未过期**（与 Renew 同一口径，issue #497）：
	// 租约已过期 ⇒ ErrLeaseLost 且**不做任何修改**——资格在到期时刻终止，
	// 过期持有者不得提交终态。判据走 taskboard.LeaseHeld，不要各写一份。
	Complete(ctx context.Context, id TaskID, token string) error
}

// 错误哨兵（宿主实现必须复用，不要各造一套：判定方按 As/Is 认人）。
var (
	// ErrNotFound 任务不存在。
	ErrNotFound = errors.New("taskboard: 任务不存在")
	// ErrTaken 任务被他人活着持有。
	ErrTaken = errors.New("taskboard: 任务已被他人认领")
	// ErrBlocked 依赖未完成。
	ErrBlocked = errors.New("taskboard: 依赖未完成")
	// ErrTerminal 任务已是终态。
	ErrTerminal = errors.New("taskboard: 任务已是终态")
	// ErrUnknownState 任务状态不在内核词表内（读不懂 ⇒ 写路径拒绝，不认领）。
	//
	// 与 Check 的 CodeUnknownState 同一事实、同一方向：体检说「这状态非法」，
	// 认领也必须拒绝——否则一条脏状态行会让副作用照常施加。
	ErrUnknownState = errors.New("taskboard: 任务状态不在词表内")
	// ErrLeaseLost 令牌不匹配（租约已易主或被释放过），或**租约已过期**
	// （Complete 侧，issue #497）。
	//
	// 令牌不匹配时，旧持有者迟到的一切动作——Release / Complete / Renew——
	// 都用它拒收：接管必然铸造新令牌，令牌不匹配即说明你不是现任持有者。
	//
	// 过期是同一件事的另一个面：**资格在到期时刻终止**。故 Complete 在
	// 「已过期但尚未被接管」的窗口里也报它——那时令牌仍然匹配，但持有者早已
	// 没有资格提交终态（终态内容不该取决于谁先提交）。
	ErrLeaseLost = errors.New("taskboard: 租约已易主")
)

// Problem 一条快照不变量违反。
type Problem struct {
	// Tenant 相关任务的租户（空 = 默认/单租户命名空间）。
	Tenant string `json:",omitempty"`
	// Task 相关任务 id。
	Task TaskID
	// Code 机器可判的类别（宿主按它分流与留痕）。
	Code string
	// Text 人读的说明。
	Text string
}
