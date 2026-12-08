// seed.go —— 进程重启后的已持久化终态回灌面（Seed / SeedE / SeedWarn）。
//
// 从 commitgate.go 按「运行期独占闸（Acquire/ReleaseLease/Status）vs 启动期
// 持久化回灌（Seed/SeedE）」拆出：便于未来按五步流程拆除 Deprecated Seed，
// 同时让两段生命周期各自独立可读。
package commitgate

import (
	"context"

	"github.com/oekit/logx"
	"github.com/oekit/pkg/errors"
)

// log 回灌留痕。Delegating 懒解析：宿主 SetDefault 之前也能用，之后自动跟随。
var log = logx.Delegating("oagentkit-commitgate")

// Seed 用**已持久化的**终态回灌闸（宿主进程重启后调用一次）。
//
// 不灌的后果与 SeqGate 同源：进程重启后闸是空的，上一进程已提交的终态被畅通无阻
// 地重复提交——正是本包要防的那件事。这是「闸被重置后没人告知」，不是「闸没生效」。
//
// 回灌面与判定面是**同一份词表判据**（issue #154）：与 Acquire 一致地经
// 注入的 isTerminal 判定，非终态行跳过不记。此前 Seed 不看 isTerminal——
// 宿主按自然写法回灌全部持久化行（含 running 等非终态）时，环节被记为已提交，
// 首次真正终态提交撞 ErrAlreadyCommitted，环节永远收不了口。
// isTerminal 为 nil 时与 Acquire 同侧（全部按终态，宁可多拦）。
//
// Store 故障**不再静默**（issue #204）：SeedIfAbsent 失败时该环节的闸实际是
// 空的——重复终态提交重新敞开，这正是本包要防的那件事。本方法没有 error
// 通道，故障经留痕面显式报告：缺省走包内 logx warn，宿主可用 [Guard.SeedE]
// （error 直返）或注入 [Guard.SeedWarn] 钩子（接告警/指标）。回灌失败与
// 「没有需要回灌的行」从此可分。
//
// Deprecated: 空 Ref（RunID 或 Step 为空）在本方法**静默跳过**，与 Acquire 的
// ErrEmptyRef 响亮失败不同侧——回灌数据不干净时坏行被吞、闸的覆盖面静默缩水。
// 请迁移到 [Guard.SeedE]：同一判定、空 Ref 返回 ErrEmptyRef、Store 故障返回
// error（五步破坏性变更流程的 Deprecated 过渡步，见 docs/api-compat.md；
// 本包仍 Stable，Seed 在 minor 边界按流程拆除）。
//
// 幂等：以同一条记录重复 Seed 结果相同。已存在的记录不会被更旧的覆盖。
//
// ctx 透传到 Store.SeedIfAbsent（issue #185）。
func (g *Guard) Seed(ctx context.Context, c Commit) {
	ctx = nonNilCtx(ctx)
	if c.Ref.RunID == "" || c.Ref.Step == "" {
		return
	}
	// 回灌面与判定面同一份判据（issue #154）：词表未知时按终态处理，
	// 与 Acquire 同侧——宁可多拦，不因缺配置漏放。
	if g.isTerminal != nil && !g.isTerminal(c.Status) {
		return
	}
	// 不覆盖语义在 Store（SeedIfAbsent）：已有记录时内存/库里的现状更新。
	// 故障吞掉的后果（issue #204）：闸为空、重复终态提交重新敞开——必须留痕。
	if err := g.store.SeedIfAbsent(ctx, c.Ref, Record{Status: c.Status, Branch: c.Branch, Seq: c.Seq}); err != nil {
		g.reportSeedFailure(c, err)
	}
}

// SeedE 是 Seed 的**响亮形态**（issue #154 空 Ref 半面 / issue #204 Store
// 故障半面）：判定与 Seed 完全同一份（isTerminal 词表、不覆盖幂等），仅失败
// 从「静默」改为返回 error——空 Ref 报 ErrEmptyRef，Store 故障原样上抛
// （带 run_id/step 上下文）。回灌失败的三个形态（坏引用、存储故障）与
// 「没有需要回灌的行」（跳过，返回 nil）从此全部可分。
//
// 多副本宿主启动对账逐行回灌时，本方法的 error **必须中止启动**或显式处置：
// 吞掉它 = 宿主认为回灌完成而闸实际是空的，同一 (run, 环节) 的终态可被
// 重复提交（副作用双写）——正是本包要防的那件事。
//
// 五步破坏性变更流程（docs/api-compat.md）：本符号是 Deprecated 过渡步给
// Seed 指定的替代；宿主迁移完成后，Seed 在 minor 边界按流程拆除。
//
// ctx 透传到 Store.SeedIfAbsent（issue #185）：取消失败按「回灌未完成」上抛，
// 不得吞掉——宿主据此决定重试或中止启动。
func (g *Guard) SeedE(ctx context.Context, c Commit) error {
	ctx = nonNilCtx(ctx)
	if c.Ref.RunID == "" || c.Ref.Step == "" {
		return errors.Wrap(ErrEmptyRef, "回灌缺环节引用", "run_id", c.Ref.RunID, "step", c.Ref.Step)
	}
	if g.isTerminal != nil && !g.isTerminal(c.Status) {
		return nil
	}
	if err := g.store.SeedIfAbsent(ctx, c.Ref, Record{Status: c.Status, Branch: c.Branch, Seq: c.Seq}); err != nil {
		return errors.Wrap(err, "回灌终态失败（闸未记上，重复终态提交将重新敞开）",
			"run_id", c.Ref.RunID, "step", c.Ref.Step)
	}
	return nil
}

// SeedWarn 回灌失败留痕钩子（可选，装配期注入）：Deprecated Seed 没有 error
// 通道，Store 故障经此显式报告。缺省（未注入）走包内 logx warn；注入即
// 接管留痕通道（宿主接告警/指标），两者不叠发。要 error 直返的响亮形态
// 用 [Guard.SeedE]。
type SeedWarn func(c Commit, cause error)

// WithSeedWarn 注入回灌失败留痕钩子（装配期调用；nil 忽略）。
func (g *Guard) WithSeedWarn(fn SeedWarn) *Guard {
	if fn != nil {
		g.seedWarn = fn
	}
	return g
}

// reportSeedFailure 回灌失败的留痕：钩子优先，缺省 logx warn——
// 「回灌失败」与「没有需要回灌的行」不可分的旧口径到此为止（issue #204）。
func (g *Guard) reportSeedFailure(c Commit, cause error) {
	if g.seedWarn != nil {
		g.seedWarn(c, cause)
		return
	}
	log.Warn("commitgate: 回灌终态失败（闸未记上，重复终态提交将重新敞开）",
		"run_id", c.Ref.RunID, "step", c.Ref.Step, logx.ErrKey, cause)
}
