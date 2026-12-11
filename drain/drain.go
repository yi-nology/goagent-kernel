// Package drain 是优雅排水（在途集合收敛 + 预算强收刀 + ctx 取消脱钩）的**兼容门面**
// （核心已于 oekit/concurrency v0.46.0 上抛至 github.com/oekit/concurrency/drain，
// 参见 oekit/concurrency#476 / kernel#662）。
//
// 生命周期: Stable（v0.33.0 定级；已转纯别名/单条转发门面，计划在下一 minor
// 拆除——详见 docs/MATURITY.md「待废弃」）。
//
// Deprecated: 请直接 import github.com/oekit/concurrency/drain 并使用
// drain.Drain / DrainSession / DetachCtx / Budget / ShutdownBudget /
// DrainBudget / Turns / SessionTurns / DefaultTimeout / ErrDeadline。
// 本包导出符号均为编译期同一类型/常量别名或单条上游转发，零运行时逻辑，
// 受 architecture-policy.yaml 的 harness-facade-stays-facade 门禁约束不得回胖。
package drain

import (
	"context"
	"time"

	"github.com/oekit/concurrency/drain"
)

type (
	// DrainBudget 排水预算（上游 drain.DrainBudget 别名）。
	//
	// 命名类型护栏随包走：负值 = 关闭排水的配置语义原样透传，不归一。
	DrainBudget = drain.DrainBudget
	// Turns 在途轮次的最小能力面：计数 + 批量取消（上游 drain.Turns 别名）。
	Turns = drain.Turns
	// SessionTurns 在途轮的可寻址能力面（上游 drain.SessionTurns 别名）。
	SessionTurns = drain.SessionTurns
)

const (
	// DefaultTimeout 缺省排水预算：覆盖绝大多数轮内余量（上游 drain.DefaultTimeout 别名）。
	DefaultTimeout = drain.DefaultTimeout
)

// ErrDeadline 排水预算耗尽的强制取消原因（上游 drain.ErrDeadline 别名）。
var ErrDeadline = drain.ErrDeadline

// Budget 解析排水预算（0=缺省；负值原样透传 = 整体关闭排水的配置语义）。
func Budget(d time.Duration) DrainBudget { return drain.Budget(d) }

// ShutdownBudget 解析**停机收尾预算**（<=0 都归缺省）。
func ShutdownBudget(d time.Duration) time.Duration { return drain.ShutdownBudget(d) }

// Drain 等在途轮自然收敛；ctx 预算耗尽（或关停链二次取消）时强制收刀。
func Drain(ctx context.Context, t Turns, budget DrainBudget) { drain.Drain(ctx, t, budget) }

// DetachCtx 轮 ctx 与根 ctx 取消脱钩：值保留、取消传播切断（budget<0 原样返回）。
func DetachCtx(ctx context.Context, budget DrainBudget) context.Context {
	return drain.DetachCtx(ctx, budget)
}

// DrainSession 只排指定会话的在途轮：预算耗尽时只强杀该会话，其余会话原样继续。
func DrainSession(ctx context.Context, t SessionTurns, sessionID string, budget DrainBudget) {
	drain.DrainSession(ctx, t, sessionID, budget)
}
