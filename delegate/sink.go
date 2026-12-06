package delegate

import (
	"context"

	"github.com/oekit/pkg/errors"
)

// ErrSealed 终态已封口：第二次终态写（或终态后的取消）被拒。
var ErrSealed = errors.New("delegate: 终态已封口（第二次终态写被拒）")

// ErrNotFound 该 ExecutionID 没有登记过（没有 Begin 过）。
var ErrNotFound = errors.New("delegate: 执行不存在")

// ErrUncertain 结果未知，必须先对账（对账前禁止重试，也禁止落终态）。
var ErrUncertain = errors.New("delegate: 结果未知，必须先对账（对账前禁止重试）")

// BeginRequest 登记一次尝试的请求。
type BeginRequest struct {
	// ExecutionID 一次委派（跨 Attempt 稳定）。
	ExecutionID ExecutionID
	// SessionID 宿主侧会话（可空）。
	SessionID SessionID
	// ExternalSessionID 执行体侧会话（可空；续跑时必须由执行体回报）。
	ExternalSessionID ExternalSessionID
}

// State 一次执行的当前状态快照。
type State struct {
	// Ref 当前有效尝试（最近一次 Begin 铸造的身份）。
	Ref ExecutionRef
	// Terminal 已落终态；nil = 尚未落定。
	Terminal *Result
	// Uncertain 结果未知（对账前不得重试）。
	Uncertain bool
}

// Sink 一次执行的**终态接纳面**（宿主用 taskboard / commitgate / sideeffect 装配）。
//
// 它只回答「这次结果能不能落、落了之后还能不能改」，不定义传输、不定义
// 执行体的线格式。四条规则都必须由实现**在存储侧的一次原子操作里**判定
// （拆成「读 → 判 → 写」三步，三步之间正是要封的窗口）：
//
//  1. Begin 铸造 AttemptID 与 Token，同一 ExecutionID 上单调递增，不重复；
//  2. Accept 只认当前 Attempt：身份不匹配返回 ErrStaleAttempt，零写入；
//  3. 终态只落一次：已有终态时任何写入（含取消）返回 ErrSealed，不改写；
//  4. Uncertain 不落终态：返回 ErrUncertain 并记下未知态，对账命中后才落。
//
// 「取消与完成竞争」由规则 3 决出唯一赢家；输家拿 ErrSealed，不是「再试一次」。
// 本接口不承诺跨进程原子性——那由宿主实现的存储保证（同 sideeffect.Store 的分工）。
type Sink interface {
	// Begin 登记一次尝试并铸造身份（AttemptID / Token 由存储铸造）。
	//
	// 同一 ExecutionID 上每次 Begin 都是一次**接管或重试**：AttemptID 严格
	// 递增、Token 换新。旧 Attempt 从此刻起提交一律 ErrStaleAttempt。
	Begin(ctx context.Context, req BeginRequest) (ExecutionRef, error)
	// Accept 以当前 Attempt 的身份提交一次结果。
	//
	// 成功返回 nil 且落一次终态；身份陈旧返回 ErrStaleAttempt；已有终态返回
	// ErrSealed；结果未知返回 ErrUncertain（不落终态）。三种拒绝都**零写入**。
	Accept(ctx context.Context, ref ExecutionRef, res Result) error
	// Cancel 取消一次执行（与 Accept 竞争终态）。
	//
	// 已有终态返回 ErrSealed；身份陈旧返回 ErrStaleAttempt；否则落一个
	// Cancelled + Known 的终态并返回 nil。
	Cancel(ctx context.Context, ref ExecutionRef) error
	// Reconcile 对账（未知态的唯一出口）。
	//
	// res 是查到的真实结果：Known ⇒ 落一次终态（已有终态则 ErrSealed）；
	// Uncertain ⇒ 仍然未知，返回 ErrUncertain，保持未知态、不猜。
	Reconcile(ctx context.Context, ref ExecutionRef, res Result) error
	// State 读当前状态（Ref / 终态 / 是否未知）。ExecutionID 未登记返回 ErrNotFound。
	State(ctx context.Context, executionID ExecutionID) (State, error)
}
