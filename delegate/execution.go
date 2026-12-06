// execution.go —— 外部执行的**身份、结果与续跑声明**（ADR-0012，issue #575）。
//
// 本文件仍只做契约面：不定义传输、不定义存储、不定义调度。它补的是
// `delegate` 原来回答不了的四件事：
//
//  1. **这是第几次尝试**：同步回执里没有执行身份，重试与接管无法区分；
//  2. **回来的是什么**：三值回执只回答「执行方有没有尝试」，
//     回答不了「完成得完整不完整、结论可不可知」；
//  3. **能不能续跑**：不支持续跑的执行方必须显式声明，禁止用「重跑」冒充；
//  4. **未知时算不算失败**：结果未知是一个**可知性**问题，不是失败。
//
// 三条硬约束：
//
//   - `AttemptID` 与围栏令牌**同源铸造**（任务式取 `taskboard.Fence`，
//     跨进程取 `handoff.Epoch`），调用方不得自增、不得补号；
//   - `Lifecycle` / `Completeness` / `Certainty` 三轴**不塌缩**——报告层的
//     七值只是投影，投影可以丢信息，判据不行；
//   - `Rejected`（执行方判定不该做）与 `Unsupported`（能力缺失）必须分得开：
//     前者修需求，后者修能力声明。
package delegate

import (
	"context"
	"fmt"
	"strings"

	"github.com/oekit/pkg/errors"
)

// ExecutionID 一次委派的稳定标识（业务上的「这件事」），跨 Attempt 不变。
type ExecutionID string

// AttemptID 一次尝试的标识。重试与接管**必须换代**。
//
// 它与围栏令牌同源铸造：取值就是该次认领的接管代次（`taskboard.Fence`
// 或 `handoff.Epoch`）。调用方不得自增、不得补号——自己补的号与存储铸的
// 令牌对不上，迟到的提交就无法被存储端条件拒绝。
type AttemptID uint64

// SessionID 宿主侧会话标识（归宿主，Kernel 只要求可携带）。
type SessionID string

// ExternalSessionID Harness 侧会话标识（归外部执行体，可空）。
type ExternalSessionID string

// ExecutionRef 一次尝试的身份三元组：提交结果时必须原样带回。
type ExecutionRef struct {
	// Execution 一次委派的稳定标识。
	Execution ExecutionID
	// Attempt 本次尝试的标识（与围栏令牌同源铸造）。
	Attempt AttemptID
	// Token 该次尝试的租约令牌（与 Attempt 同源铸造）。
	Token string
}

// Validate 判身份三元组是否自洽。
//
// 三项缺一不可：没有 ExecutionID 无法跨尝试归并；AttemptID 为 0 不是一次
// 真实尝试；没有令牌就无法与存储铸的围栏对账。
func (r ExecutionRef) Validate() error {
	if strings.TrimSpace(string(r.Execution)) == "" {
		return errors.New("delegate: 执行身份缺少 ExecutionID")
	}
	if r.Attempt == 0 {
		return errors.New("delegate: 执行身份缺少 AttemptID（0 不是一次真实尝试）")
	}
	if strings.TrimSpace(r.Token) == "" {
		return errors.New("delegate: 执行身份缺少租约令牌")
	}
	return nil
}

// ResumePolicy 续跑策略。不支持续跑必须显式声明，不得省略。
type ResumePolicy string

const (
	// ResumeUnsupported 不支持续跑：任何续跑请求都必须被拒绝。
	ResumeUnsupported ResumePolicy = "unsupported"
	// ResumeSameSession 只能在原外部会话仍存活时续跑；会话失联即终止，
	// 不得新开一个 Attempt 冒充续跑。
	ResumeSameSession ResumePolicy = "same_session"
	// ResumePortable 可跨进程续跑：以宿主检查点为准，外部会话可重建。
	ResumePortable ResumePolicy = "portable"
)

// Valid 报告策略是否在词表内。
func (p ResumePolicy) Valid() bool {
	switch p {
	case ResumeUnsupported, ResumeSameSession, ResumePortable:
		return true
	default:
		return false
	}
}

// AllResumePolicies 返回续跑策略词表的全部取值（新切片，调用方可安全修改）。
func AllResumePolicies() []ResumePolicy {
	return []ResumePolicy{ResumeUnsupported, ResumeSameSession, ResumePortable}
}

// CheckResume 判该策略能否续跑；不支持时返回 ErrResumeUnsupported。
//
// 词表外的值不按「不支持」处理：那是声明缺陷，按不支持处理会把
// 「写错了」静默吸收成「没有这个能力」，修法完全不同。
func (p ResumePolicy) CheckResume() error {
	switch p {
	case ResumeUnsupported:
		return errors.Wrap(ErrResumeUnsupported, "delegate: 执行方不支持续跑（禁止用重跑冒充续跑）")
	case ResumeSameSession, ResumePortable:
		return nil
	default:
		return fmt.Errorf("delegate: 续跑策略 %q 不在词表内（unsupported / same_session / portable）", string(p))
	}
}

// Lifecycle 执行生命周期。终局态互斥；`pending` / `running` 不是终局。
type Lifecycle string

const (
	// LifecyclePending 已提交、尚未开始。
	LifecyclePending Lifecycle = "pending"
	// LifecycleRunning 正在执行。
	LifecycleRunning Lifecycle = "running"
	// LifecycleCompleted 执行结束（**不表示结果完整**，完整性另判）。
	LifecycleCompleted Lifecycle = "completed"
	// LifecycleFailed 执行失败（执行方做过尝试）。
	LifecycleFailed Lifecycle = "failed"
	// LifecycleTimeout 超时（会话墙钟判定；跨续跑轮不重置）。
	LifecycleTimeout Lifecycle = "timeout"
	// LifecycleCancelled 已取消（与完成的竞争由终态独占闸裁决）。
	LifecycleCancelled Lifecycle = "cancelled"
	// LifecycleRejected 执行方判定不该做（对应 StatusRefused）。
	//
	// 它与 LifecycleUnsupported 是两件事：Rejected 是需求问题（改需求或换执行方），
	// Unsupported 是能力问题（补能力声明）。合并会让委托方去修不存在的缺陷。
	LifecycleRejected Lifecycle = "rejected"
	// LifecycleUnsupported 能力缺失，未执行（对应 ErrUnsupported，没有回执）。
	LifecycleUnsupported Lifecycle = "unsupported"
)

// Valid 报告生命周期是否在词表内。
func (l Lifecycle) Valid() bool {
	switch l {
	case LifecyclePending, LifecycleRunning, LifecycleCompleted,
		LifecycleFailed, LifecycleTimeout, LifecycleCancelled,
		LifecycleRejected, LifecycleUnsupported:
		return true
	default:
		return false
	}
}

// Terminal 报告是否终局态（不再迁移）。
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
		LifecyclePending, LifecycleRunning, LifecycleCompleted,
		LifecycleFailed, LifecycleTimeout, LifecycleCancelled,
		LifecycleRejected, LifecycleUnsupported,
	}
}

// Completeness 结果完整性。
//
// 与 Lifecycle 的关系：**有产出才可能部分完成**。`completed / timeout /
// cancelled / failed` 都可以报 `partial`（超时/取消/失败前可能已产出部分结果）；
// `rejected / unsupported` 是「未执行」，必须 `full`；`pending / running`
// 尚未终局，不得报 `partial`。
type Completeness string

const (
	// CompletenessFull 完整。
	CompletenessFull Completeness = "full"
	// CompletenessPartial 部分完成：Missing 必填，至少一项。
	CompletenessPartial Completeness = "partial"
)

// Valid 报告完整性是否在词表内。
func (c Completeness) Valid() bool {
	return c == CompletenessFull || c == CompletenessPartial
}

// Certainty 结论的可知性。与 Lifecycle **正交**：本地尝试可以已失败，
// 而外部效果仍然未知。
type Certainty string

const (
	// CertaintyKnown 结论已知。
	CertaintyKnown Certainty = "known"
	// CertaintyUncertain 结论未知：只进对账，不得当成功，也不得当失败。
	CertaintyUncertain Certainty = "uncertain"
)

// Valid 报告可知性是否在词表内。
func (c Certainty) Valid() bool {
	return c == CertaintyKnown || c == CertaintyUncertain
}

// Result 一次尝试的结果：生命周期 / 完整性 / 可知性三轴。
//
// 零值不是合法结果——三个轴都必须显式给出。这是刻意的：让「忘了判完整性」
// 在 Validate 处当场红，而不是静默按完整成功处理。
type Result struct {
	// Lifecycle 生命周期。
	Lifecycle Lifecycle
	// Completeness 完整性（completed / timeout / cancelled / failed 可 partial；
	// rejected / unsupported 是未执行，必须 full）。
	Completeness Completeness
	// Certainty 可知性。
	Certainty Certainty
	// Missing 缺失面（Completeness=Partial 时必填，至少一项非空）。
	Missing []string
	// Reason 原因：failed / timeout / rejected / unsupported / uncertain 必填。
	Reason string
	// ExternalSession 外部会话标识（可空；空表示执行方未建立或未回报会话）。
	ExternalSession ExternalSessionID
	// UsageReporting 执行方是否回报了用量；false 表示不知道，不是 0。
	UsageReporting bool
	// Artifacts 产出物引用（原样携带）。
	Artifacts []string
}

// Validate 判结果三轴是否自洽。
//
// 判据（不满足即报错，不静默补全）：
//
//   - 三轴都在词表内；
//   - partial 只允许出现在**实际执行过**的终态（completed / timeout /
//     cancelled / failed）：超时/取消/失败前可能已产出部分结果；rejected /
//     unsupported 是未执行，pending / running 尚未终局，都不得报 partial；
//   - partial 必须给缺失面（没有缺失面的「部分完成」无法使用）；
//   - full 不得带缺失面（自相矛盾）；
//   - failed / timeout / rejected / unsupported 必须给原因；
//   - uncertain 必须给原因——不知道结论，至少要知道为什么不知道。
func (r Result) Validate() error {
	if !r.Lifecycle.Valid() {
		return fmt.Errorf("delegate: 生命周期 %q 不在词表内", string(r.Lifecycle))
	}
	if !r.Completeness.Valid() {
		return fmt.Errorf("delegate: 完整性 %q 不在词表内（full / partial）", string(r.Completeness))
	}
	if !r.Certainty.Valid() {
		return fmt.Errorf("delegate: 可知性 %q 不在词表内（known / uncertain）", string(r.Certainty))
	}
	if r.Completeness == CompletenessPartial {
		switch r.Lifecycle {
		case LifecycleCompleted, LifecycleTimeout, LifecycleCancelled, LifecycleFailed:
			// 有产出才可能部分完成。
		default:
			return fmt.Errorf("delegate: %s 是未执行或非终态，不得报 partial（有产出才可能部分完成）", string(r.Lifecycle))
		}
	}
	missing := nonEmpty(r.Missing)
	if r.Completeness == CompletenessPartial && len(missing) == 0 {
		return errors.New("delegate: partial 的结果没有缺失面——「部分完成」但说不出缺什么，无法使用")
	}
	if r.Completeness == CompletenessFull && len(missing) > 0 {
		return errors.New("delegate: full 的结果带了缺失面（双方对「完整」的理解不一致）")
	}
	switch r.Lifecycle {
	case LifecycleFailed, LifecycleTimeout, LifecycleRejected, LifecycleUnsupported:
		if strings.TrimSpace(r.Reason) == "" {
			return fmt.Errorf("delegate: %s 的结果没有原因——没有原因就无从决定重试、改需求还是补能力", string(r.Lifecycle))
		}
	}
	if r.Certainty == CertaintyUncertain && strings.TrimSpace(r.Reason) == "" {
		return errors.New("delegate: uncertain 的结果没有原因——不知道结论，至少要知道为什么不知道")
	}
	return nil
}

// LifecycleForStatus 把回执三值映射到生命周期的对应分支。
//
// 映射是单向的：Status 回答「执行方有没有尝试」，Lifecycle 回答「终局是什么」。
// `completed → completed`、`failed → failed`、`refused → rejected`。
// `unsupported` **不**在映射内：能力判定在提交前就拒绝，根本没有回执。
func LifecycleForStatus(s Status) (Lifecycle, error) {
	switch s {
	case StatusCompleted:
		return LifecycleCompleted, nil
	case StatusFailed:
		return LifecycleFailed, nil
	case StatusRefused:
		return LifecycleRejected, nil
	default:
		return "", fmt.Errorf("delegate: 回执状态 %q 不在词表内（completed / failed / refused）", string(s))
	}
}

// Executor 外部执行体的最小契约面：声明能力与续跑策略、执行一次尝试、接受取消。
//
// 传输、进程托管、会话握手归适配器；本接口只定「交出去的是什么、回来的是什么」。
// `Start` 是同步收敛语义：调用方要异步，自己把它放进 goroutine，仍可凭同一份
// ExecutionRef 从另一 goroutine 调 `Cancel`。
//
// 实现必须：
//
//   - `Start` 入口重新校验 `Offer().Accept(req)`：能力不足返回 ErrUnsupported
//     且**零执行**（路由层判过一次不等于执行入口不用判——中间可能换过 offer）；
//   - 提交结果时按调用方传入的 ExecutionRef 归属，不得自造 AttemptID；
//   - 结果三轴自洽（`Result.Validate` 失败即为实现违约）；
//   - 结论未知时返回 `CertaintyUncertain` 的正常结果，而不是 error——
//     error 只用于产不出回执的传输/基础设施故障。
type Executor interface {
	// Offer 声明能力面（与 Route 同一份宿主词表）。
	Offer() Offer
	// ResumePolicy 声明续跑策略；不支持必须显式声明，不得省略。
	ResumePolicy() ResumePolicy
	// Start 提交一次尝试并等待收敛。
	Start(ctx context.Context, ref ExecutionRef, req Request) (Receipt, Result, error)
	// Cancel 请求取消当前尝试；取消与完成的竞争由终态独占闸裁决。
	Cancel(ctx context.Context, ref ExecutionRef) error
}

// ErrStaleAttempt 迟到的尝试：身份或令牌已不是存储当前值。
var ErrStaleAttempt = errors.New("delegate: 迟到的尝试（身份或令牌已过期）")

// ErrResumeUnsupported 执行方不支持续跑。
var ErrResumeUnsupported = errors.New("delegate: 执行方不支持续跑")

// ErrUncertain 结果未知：必须先对账，禁止盲目重试。
var ErrUncertain = errors.New("delegate: 结果未知，必须先对账")

// nonEmpty 返回去掉空白后非空的项（原顺序）。
func nonEmpty(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(item) != "" {
			out = append(out, item)
		}
	}
	return out
}
