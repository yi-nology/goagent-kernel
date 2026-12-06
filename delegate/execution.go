package delegate

import (
	"fmt"
	"strings"

	"github.com/oekit/pkg/errors"
)

// ── 执行身份四元组 ──────────────────────────────────────────────────────
//
// 一次委派执行有四种身份，**禁止压成一个 ID**：
//
//	ExecutionID       一次委派（业务上的「这件事」），跨 Attempt 稳定；
//	AttemptID         一次尝试（重试 / 接管即换代），单调递增；
//	SessionID         宿主侧会话，归宿主；
//	ExternalSessionID 执行体侧会话，归执行体，可空。
//
// AttemptID 与围栏令牌必须**同一次原子操作铸造**（跨进程形态取交接代次）。
// 本包不 import taskboard / handoff：AttemptID 与 taskboard.Fence 同为
// uint64，宿主直接转换即可——认识协调面会让委托契约反向依赖协调机制。

// ExecutionID 一次委派的稳定标识（跨 Attempt 不变）。
type ExecutionID string

// AttemptID 一次尝试的标识（重试 / 接管即换代，单调递增）。
//
// 它必须取自存储侧铸造的围栏代次，不得由调用方自增或补号：自增的
// AttemptID 在跨进程下会重复，而「陈旧提交」正是靠它拒收的。
type AttemptID uint64

// SessionID 宿主侧会话标识（归宿主；本包只透传）。
type SessionID string

// ExternalSessionID 执行体侧会话标识（归执行体；没有会话概念时为空）。
type ExternalSessionID string

// ErrStaleAttempt 提交身份不是当前 Attempt（已被接管或令牌不匹配）。
var ErrStaleAttempt = errors.New("delegate: 提交身份不是当前 Attempt（已陈旧）")

// ExecutionRef 一次尝试的完整身份。
//
// 结果提交必须带 (ExecutionID, AttemptID, Token) 三元组；三者与存储当前值
// 不一致即拒收，且**不产生任何终态写与副作用**。会话字段不参与该判定：
// 它们是两个命名空间，同名也不代表同一次尝试。
type ExecutionRef struct {
	// ExecutionID 一次委派（跨 Attempt 稳定）。
	ExecutionID ExecutionID
	// AttemptID 本次尝试（与围栏令牌同源铸造）。
	AttemptID AttemptID
	// SessionID 宿主侧会话（可空）。
	SessionID SessionID
	// ExternalSessionID 执行体侧会话（可空）。
	ExternalSessionID ExternalSessionID
	// Token 本次尝试的围栏令牌（由存储铸造，不得由调用方生成）。
	Token string
}

// Validate 判身份四元组是否自洽。
//
// 判据：ExecutionID / Token 非空，AttemptID > 0；会话字段可空。
// 零值 AttemptID 不是「第一次尝试」而是「没有铸造过」——放它通过会让
// 任何拿零值身份提交的结果都像是当前 Attempt（陈旧判定永远不中）。
func (r ExecutionRef) Validate() error {
	if strings.TrimSpace(string(r.ExecutionID)) == "" {
		return errors.New("delegate: 执行身份缺 ExecutionID（没有它无法把两次尝试归到同一件事）")
	}
	if r.AttemptID == 0 {
		return errors.New("delegate: 执行身份缺 AttemptID（零值表示没有铸造过，不是第一次尝试）")
	}
	if strings.TrimSpace(r.Token) == "" {
		return errors.New("delegate: 执行身份缺 Token（围栏令牌必须由存储铸造）")
	}
	return nil
}

// SameAttempt 判两份身份是否指向**同一次尝试**。
//
// 只比三元组 (ExecutionID, AttemptID, Token)：会话字段是两个命名空间，
// 同名不代表同一次尝试，纳入比较会把「同一会话的新尝试」误判成同一次。
func (r ExecutionRef) SameAttempt(other ExecutionRef) bool {
	return r.ExecutionID == other.ExecutionID &&
		r.AttemptID == other.AttemptID &&
		r.Token == other.Token
}

// CheckAttempt 判 incoming 是否仍是 current 这一次尝试。
//
// current 是存储侧记录的当前尝试；incoming 是提交方出示的身份。
// 不一致返回 ErrStaleAttempt，且调用方**不得**在返回错误后写终态或施加
// 任何副作用。错误信息不带 Token（它是凭据，不该出现在日志里）。
func CheckAttempt(current, incoming ExecutionRef) error {
	if err := incoming.Validate(); err != nil {
		return err
	}
	if !current.SameAttempt(incoming) {
		return errors.Wrap(ErrStaleAttempt, fmt.Sprintf(
			"delegate: 提交身份不是当前 Attempt（当前 execution=%s attempt=%d，收到 execution=%s attempt=%d）",
			current.ExecutionID, current.AttemptID, incoming.ExecutionID, incoming.AttemptID))
	}
	return nil
}

// ExecutionRequest 一次异步执行的提交请求。
//
// 与同步能力路由的 Request 分工：Request 回答「能不能交给它」，本类型回答
// 「交出去的是哪一次」——ExecutionID 由宿主给定，AttemptID / Token 由执行侧
// （或宿主的存储面）铸造，体现在返回的 ExecutionRef 里。
type ExecutionRequest struct {
	// ExecutionID 一次委派（跨 Attempt 稳定）。
	ExecutionID ExecutionID
	// SessionID 宿主侧会话（可空）。
	SessionID SessionID
	// Goal 目标描述（自然语言，解释归执行体）。
	Goal string
	// Needs 本次执行必需的能力（与 Request.Needs 同一份宿主词表）。
	Needs []Capability
	// Resume 要求续跑既有会话（不是「重跑一遍」）。
	Resume bool
}

// Validate 判提交请求是否自洽。
func (r ExecutionRequest) Validate() error {
	if strings.TrimSpace(string(r.ExecutionID)) == "" {
		return errors.New("delegate: 提交请求缺 ExecutionID（同一件事的多次尝试无法归并）")
	}
	if strings.TrimSpace(r.Goal) == "" {
		return errors.New("delegate: 提交请求缺目标（没有目标就无法判定完成）")
	}
	return nil
}

// ── 生命周期 / 完整性 / 可知性 ──────────────────────────────────────────

// Lifecycle 执行生命周期（回答「执行走到哪了」）。
//
// 它与 Completeness（结果完整吗）和 Certainty（结果可知吗）是**三根正交的轴**：
// Completed 只表示执行结束，不等于结果完整，更不等于结果可知。
type Lifecycle string

const (
	// LifecyclePending 已提交、尚未开始。
	LifecyclePending Lifecycle = "pending"
	// LifecycleRunning 执行中。
	LifecycleRunning Lifecycle = "running"
	// LifecycleCompleted 执行结束（不表示结果完整——完整与否看 Completeness）。
	LifecycleCompleted Lifecycle = "completed"
	// LifecycleFailed 执行失败（执行方做过尝试）。
	LifecycleFailed Lifecycle = "failed"
	// LifecycleTimeout 超时（时限判定，不是「执行方说没做完」）。
	LifecycleTimeout Lifecycle = "timeout"
	// LifecycleCancelled 已取消（取消与完成竞争由终态闸决出唯一终态）。
	LifecycleCancelled Lifecycle = "cancelled"
	// LifecycleRejected 执行方判定不该做（没有尝试），**不得**并入失败。
	LifecycleRejected Lifecycle = "rejected"
	// LifecycleUnsupported 能力缺失（未执行），**不得**并入拒绝或失败。
	LifecycleUnsupported Lifecycle = "unsupported"
)

// Valid 生命周期是否在词表内。
func (l Lifecycle) Valid() bool {
	switch l {
	case LifecyclePending, LifecycleRunning, LifecycleCompleted, LifecycleFailed,
		LifecycleTimeout, LifecycleCancelled, LifecycleRejected, LifecycleUnsupported:
		return true
	default:
		return false
	}
}

// Terminal 是否终局态。
//
// Pending / Running 不是终局；其余六个是。终局态互斥：终态写只能发生一次
// （由终态闸判定），取消与完成竞争也只能有一个赢家。
func (l Lifecycle) Terminal() bool {
	switch l {
	case LifecycleCompleted, LifecycleFailed, LifecycleTimeout,
		LifecycleCancelled, LifecycleRejected, LifecycleUnsupported:
		return true
	default:
		return false
	}
}

// AllLifecycles 返回生命周期词表的全部取值（新切片，调用方可安全修改）。
func AllLifecycles() []Lifecycle {
	return []Lifecycle{
		LifecyclePending, LifecycleRunning, LifecycleCompleted, LifecycleFailed,
		LifecycleTimeout, LifecycleCancelled, LifecycleRejected, LifecycleUnsupported,
	}
}

// Completeness 结果完整性（回答「结果全做完了吗」）。
//
// 只有 Completed 有意义：把部分完成当 Full 是把截断的结果判成完整成功。
type Completeness string

const (
	// CompletenessFull 结果完整（全部请求范围都完成了）。
	CompletenessFull Completeness = "full"
	// CompletenessPartial 结果部分完成（必须携带缺失面 Missing）。
	CompletenessPartial Completeness = "partial"
)

// Valid 完整性取值是否在词表内。
func (c Completeness) Valid() bool {
	return c == CompletenessFull || c == CompletenessPartial
}

// AllCompletenesses 返回完整性词表的全部取值（新切片）。
func AllCompletenesses() []Completeness {
	return []Completeness{CompletenessFull, CompletenessPartial}
}

// Certainty 结果可知性（回答「我们真的知道结果吗」）。
//
// 与 Lifecycle **正交**：本地尝试可以已经失败，而外部效果仍然未知。
// Uncertain 不是失败——把它当失败会触发一次可能重复的副作用。
type Certainty string

const (
	// CertaintyKnown 结果已知。
	CertaintyKnown Certainty = "known"
	// CertaintyUncertain 结果未知（必须走对账，对账前禁止重试）。
	CertaintyUncertain Certainty = "uncertain"
)

// Valid 可知性取值是否在词表内。
func (c Certainty) Valid() bool {
	return c == CertaintyKnown || c == CertaintyUncertain
}

// AllCertainties 返回可知性词表的全部取值（新切片）。
func AllCertainties() []Certainty {
	return []Certainty{CertaintyKnown, CertaintyUncertain}
}

// ── 续跑声明 ────────────────────────────────────────────────────────────

// ResumePolicy 执行体的会话续跑能力声明。
//
// **必须显式声明**：支持续跑写 Supported，不支持写 Unsupported；空值不是
// 「没声明」而是不合法（Capabilities.Validate 会拒）。不允许用「重跑」冒充
// 「续跑」——重跑会重复施加副作用，而续跑不会。
type ResumePolicy string

const (
	// ResumeSupported 支持从既有会话续跑（恢复点与历史完整性要求由执行体声明）。
	ResumeSupported ResumePolicy = "supported"
	// ResumeUnsupported 不支持续跑（不是「暂时没测」，是契约上的否定）。
	ResumeUnsupported ResumePolicy = "unsupported"
)

// Valid 续跑声明是否在词表内。
func (p ResumePolicy) Valid() bool {
	return p == ResumeSupported || p == ResumeUnsupported
}

// Allows 是否允许续跑（只有显式 Supported 才允许；其余一律按拒绝处理）。
func (p ResumePolicy) Allows() bool { return p == ResumeSupported }

// AllResumePolicies 返回续跑词表的全部取值（新切片）。
func AllResumePolicies() []ResumePolicy {
	return []ResumePolicy{ResumeSupported, ResumeUnsupported}
}

// ErrResumeUnsupported 执行体不支持续跑，调用方却要求续跑。
var ErrResumeUnsupported = errors.New("delegate: 执行体不支持续跑（禁止用重跑冒充续跑）")

// CheckResume 判这次续跑要求能否被该声明满足。
//
// 不支持续跑时返回 ErrResumeUnsupported；调用方**不得**改成「重跑一遍」，
// 那会重复施加副作用。声明本身不合法（空值 / 词表外）同样报错。
func CheckResume(p ResumePolicy) error {
	if !p.Valid() {
		return fmt.Errorf("delegate: 续跑声明 %q 不在词表内（supported / unsupported）", p)
	}
	if !p.Allows() {
		return errors.Wrap(ErrResumeUnsupported, "delegate: 本次要求续跑，但执行体声明为 unsupported")
	}
	return nil
}

// ── 能力矩阵 ────────────────────────────────────────────────────────────

// Capabilities 执行体能力矩阵（宿主侧对 delegate.Capability 词表的投影）。
//
// 这不是第三套词表：八个字段回答的是「执行体声明提供什么」，能力的
// 子集判定仍走 Offer.Accept 与 Route（宿主词表 Capability）。隔离等级
// 原样携带宿主词形，是否达标由 backend.Spec 判定——本包不另立档位。
type Capabilities struct {
	// StructuredOutput 是否保证结构化输出（Schema 约束由宿主解释）。
	StructuredOutput bool
	// Streaming 是否提供增量事件。
	Streaming bool
	// Cancellation 是否支持取消（收敛边界由执行体声明）。
	Cancellation bool
	// Resume 续跑能力声明（**必须显式**，空值不合法）。
	Resume ResumePolicy
	// ToolExecution 是否执行工具调用（工具面是否可观测由宿主解释）。
	ToolExecution bool
	// UsageReporting 是否回报 token / 费用；不回报也合法，但结果不得补零。
	UsageReporting bool
	// ArtifactOutput 是否产出可回收的 Artifact 引用。
	ArtifactOutput bool
	// Isolation 隔离等级（宿主词形，原样携带；达标判定归 backend.Spec）。
	Isolation string
}

// Validate 判能力声明是否自洽。
//
// 唯一必填项是 Resume：不支持续跑的执行体也必须写 Unsupported，留空不是
// 「没声明」而是不合法——空值会被当成「没有续跑能力」还是「忘了声明」，
// 两种解释的处置不同，契约不能留这个歧义。
func (c Capabilities) Validate() error {
	if !c.Resume.Valid() {
		return fmt.Errorf(
			"delegate: 执行体没有显式声明续跑能力（Resume=%q；不支持也必须写 unsupported）", c.Resume)
	}
	return nil
}
