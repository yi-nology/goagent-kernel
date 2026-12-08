// managed_types.go —— 受管任务执行器的接口接缝、配置与构造面。
//
// 从 managed.go 按「契约与装配 vs 四步编排执行」拆出：调用方接入受管执行器
// 只需读本文件的接口与配置契约；四步编排流（Claim → SideEffect → Checkpoint
// → Complete）集中在 managed.go。
package worker

import (
	"context"
	"time"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/checkpoint"
	"github.com/yi-nology/goagent-kernel/sideeffect"
	"github.com/yi-nology/goagent-kernel/taskboard"
)

// EffectRunner 受管执行器依赖的副作用编排面（*sideeffect.Runner 满足）。
//
// 收成接口而不是直接收 *sideeffect.Runner：执行器的用例要能精确构造
// 「Applied / Replayed / Contended / Uncertain」四种结论，而这两种结论的
// 真实构造需要完整的存储替身；接口让编排判据与存储实现解耦（生产构造
// 仍只接受 *sideeffect.Runner 的实现，见 NewManagedExecutor）。
type EffectRunner interface {
	// ExecuteWith 抢闸 → 准备 → 持有资格检查 → 施加 → 记账（语义见
	// sideeffect.Runner.ExecuteWith）。
	ExecuteWith(ctx context.Context, act sideeffect.Action, eff sideeffect.Effect) (sideeffect.Outcome, sideeffect.Result, error)
	// Reconcile 对账裁决结果未知的 Key（语义见 sideeffect.Runner.Reconcile）。
	Reconcile(ctx context.Context, act sideeffect.Action, res sideeffect.Resolution) (sideeffect.Outcome, sideeffect.Result, error)
}

// Progress 进度快照的提交面（*checkpoint.Committer 满足）。
//
// 只收 Commit 一个方法：单调判定（SaveIfNewer + 进程内闸）在 Committer /
// StoreCAS 里，本执行器不重写。
type Progress interface {
	Commit(ctx context.Context, s checkpoint.Snapshot) error
}

// LeasedProgress 带**持有凭据**的进度提交面（*checkpoint.Committer 满足，
// 经 CommitFenced）。
//
// 进度实现了它时，执行器把本次认领的接管代次（@@LeaseSession.Fence@@）
// 一并交给存储：陈旧代次的迟到提交由**存储侧**拒绝（check-then-act 的
// 窗口靠这个关，调用前的资格确认关不住它，见 checkpoint.FencedStoreCAS）。
// 未实现时退回普通 Commit——资格确认仍在（提交前 AssertOwned），但
// 「确认通过之后、写入落地之前」的窗口只剩 TTL 量级的兜底，宿主要严格
// 一致的状态提交必须装配支持栅栏判据的存储。
type LeasedProgress interface {
	// CommitFenced 带接管代次的条件提交（语义见 checkpoint.FencedStoreCAS）。
	CommitFenced(ctx context.Context, s checkpoint.Snapshot, fence uint64) error
}

// ManagedConfig 执行器配置（零值不可用；NewManagedExecutor 做装配期校验）。
type ManagedConfig struct {
	// Agent 任务认领者标识（必填）。
	Agent taskboard.AgentID
	// ClaimTTL 认领租约有效期（必填，>0）。
	//
	// # ClaimTTL 覆盖什么、不覆盖什么（issue #265）
	//
	// **覆盖**：两次续期之间的资格容忍窗。本执行器为每次 Execute 开
	// 租约会话（见 @@LeaseSession@@），执行期间按 RenewInterval 节拍续期
	// ——TTL 不再是「整个任务必须做完」的截止线，长任务不会只因超时
	// 就被接管。
	//
	// **不覆盖**：
	//   - **续期断档**：节拍短于 TTL 是资格的前提（节拍 ≥ TTL 会被装配
	//     期拒绝）。存储抖动或进程暂停跨满 TTL ⇒ 任务可被接管；接管后
	//     旧持有者的迟到提交由存储端条件提交（@@LeasedProgress@@）与
	//     Complete 的令牌校验拒绝——TTL 是资格的容忍窗，不是免死金牌；
	//   - **副作用闸的租约**（sideeffect.Runner 的 TTL 另配）与**下游
	//     栅栏**（sideeffect.FencedSink）——两份独立判据面，本执行器的
	//     续期不替它们续；
	//   - **进度归属**：租约只答「任务归谁」。谁有权写这个 run 的恢复点，
	//     由进度存储的代次判定答（checkpoint.FencedStoreCAS）。
	ClaimTTL time.Duration
	// RenewInterval 租约续期节拍（可选；零值 = ClaimTTL/3）。
	//
	// 必须短于 ClaimTTL（装配期拒绝）。调度策略的正式化（按到期时刻动态
	// 安排、抖动、退避）是 #266 的车道；本字段是换装点。
	RenewInterval time.Duration
	// Progress 进度提交面（可选；nil = 本执行器不提交进度）。
	//
	// 实现 @@LeasedProgress@@（如 *checkpoint.Committer，其存储实现
	// checkpoint.FencedStoreCAS 时）即获得存储端的迟到提交拒绝；
	// 只有 Commit 时提交前仍有资格确认，但 check-then-act 窗口没有
	// 存储侧判据兜底。
	Progress Progress
}

// ManagedWork 一个受管任务要做的动作（由宿主按任务给出）。
type ManagedWork struct {
	// Action 副作用动作。Key / Resource 留空时由任务 id 派生（默认键的
	// 作用域口径见 Scope）：零作用域时 key = "task:" + id、resource = id
	// （旧口径逐字不变）；有作用域时按 @@sideeffect.ActionKeyBuilder@@
	// 全段转义拼接。同一次任务的重试因此天然共用同一个幂等键；宿主需要
	// 更细的粒度时显式给（拼装走 ActionKeyBuilder，不要各自拼字符串——
	// 拼法分散就是口径漂移的开始）。
	Action sideeffect.Action
	// Scope 动作身份的**作用域段**（可选；宿主词汇——运行 id、环境名、
	// 任务板未覆盖的命名空间维度……本仓不解释段的内容，见
	// sideeffect.ActionKeyBuilder 的词汇归属说明）。
	//
	// 默认键的作用域段自动并入两项：
	//   - 任务板的租户（@@Task.Tenant@@ 非空时）——与任务板的作用域口径
	//     对齐：coord 的任务板分租户，副作用闸不分就会跨租户互相重放
	//     （issue #261）；
	//   - 本字段给的段（按给出顺序拼接）。
	//
	// 稳定性：同一逻辑动作的所有重试必须给同一组段——Attempt / 重试
	// 计数 / 时间戳不得入段（入段即每次重试一个新动作，幂等闸形同虚设）。
	Scope []string
	// Effect 执行体（Prepare / Apply；Apply 必填）。
	Effect sideeffect.Effect
	// Snapshot 成功后构造进度快照（可选；nil = 不记录进度）。
	//
	// 返回 false 表示「这次任务没有进度可记」（不是错误，也不阻塞 Complete）。
	// 配置了 Snapshot 但没有装配 Progress ⇒ 装配期之外的显式错误，不会
	// 静默跳过（静默跳过会让宿主以为进度落了库）。
	Snapshot func(task taskboard.Task, res sideeffect.Result) (checkpoint.Snapshot, bool, error)
}

// ManagedExecutor 受管任务执行器（可组合组件；无共享可变状态）。
type ManagedExecutor struct {
	board      taskboard.RenewingBoard
	effects    EffectRunner
	progress   Progress
	agent      taskboard.AgentID
	claimTTL   time.Duration
	renewEvery time.Duration
}

// NewManagedExecutor 装配执行器。
func NewManagedExecutor(board taskboard.RenewingBoard, effects EffectRunner, cfg ManagedConfig) (*ManagedExecutor, error) {
	switch {
	case board == nil:
		return nil, errors.Wrap(ErrInvalidConfig, "worker: 受管执行器缺任务板（Claim/Complete 无处落地）")
	case effects == nil:
		return nil, errors.Wrap(ErrInvalidConfig, "worker: 受管执行器缺副作用编排面（执行意图无处登记）")
	case cfg.Agent == "":
		return nil, errors.Wrap(ErrInvalidConfig, "worker: 受管执行器缺 Agent 标识")
	case cfg.ClaimTTL <= 0:
		return nil, errors.Wrap(ErrInvalidConfig, "worker: 受管执行器的认领 TTL 必须为正")
	case cfg.RenewInterval < 0 || (cfg.RenewInterval > 0 && cfg.RenewInterval >= cfg.ClaimTTL):
		return nil, errors.Wrap(ErrInvalidConfig,
			"worker: 受管执行器的续期节拍必须短于认领 TTL（节拍是资格容忍窗里的巡逻频率，不是补票）",
			"ttl", cfg.ClaimTTL.String(), "renewInterval", cfg.RenewInterval.String())
	}
	return &ManagedExecutor{
		board:      board,
		effects:    effects,
		progress:   cfg.Progress,
		agent:      cfg.Agent,
		claimTTL:   cfg.ClaimTTL,
		renewEvery: cfg.RenewInterval,
	}, nil
}
