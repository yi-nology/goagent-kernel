package controlplane

import (
	"fmt"
	"slices"
	"strings"

	"github.com/oekit/pkg/errors"
)

// CommandType 执行干预指令种类。
//
// 它是 Action 的**别名**而不是第二套词表：九类指令与 force_release /
// adjudicate / terminate 共用同一份留痕词表（interventionActions），
// 审计面、能力协商、裁决面看到的是同一个取值。
type CommandType = Action

// 九类执行干预指令的常量定义在 audit.go（它们同时是介入动作，必须与
// force_release / adjudicate / terminate 共用同一份留痕词表）；
// 本文件只定义指令形状、能力声明与裁决判据。

// commandTypes 九类指令的唯一来源（顺序即展示顺序）。
var commandTypes = []CommandType{
	ActionPause, ActionResume, ActionCancel, ActionSteer, ActionQueue,
	ActionTakeover, ActionRetry, ActionReopen, ActionRerunFrom,
}

// AllCommandTypes 返回全部执行干预指令（副本）。
func AllCommandTypes() []CommandType { return slices.Clone(commandTypes) }

// IsCommandType 报告取值是否在九类指令内。
func IsCommandType(t CommandType) bool { return slices.Contains(commandTypes, t) }

// stepScoped 报告指令是否必须绑定步骤。
func stepScoped(t CommandType) bool {
	switch t {
	case ActionRetry, ActionReopen, ActionRerunFrom:
		return true
	default:
		return false
	}
}

// terminalAllowed 终局运行上仍允许的指令：只有显式重开与从某步重跑。
// Pause/Resume/Cancel/Steer/Queue/Takeover/Retry 在终局运行上无意义。
func terminalAllowed(t CommandType) bool {
	return t == ActionReopen || t == ActionRerunFrom
}

// CommandTarget 指令目标身份。
type CommandTarget struct {
	// RunID 运行身份（必填）。
	RunID string
	// StepID 步骤身份（Retry / Reopen / RerunFrom 必填）。
	StepID string
	// AttemptID 尝试代次（可空；重试/接管场景由宿主带期望代次）。
	AttemptID uint64
}

// Command 一条执行干预指令。
//
// 公共字段承载「目标、期望代次、操作者与依据」：期望代次是乐观并发闸
// （与存储当前代次不等即过期拒收），操作者与依据是留痕必填项。
type Command struct {
	// ID 指令幂等键（重复投递必须可判重；不得随机生成）。
	ID string
	// Type 指令种类。
	Type CommandType
	// Target 目标身份。
	Target CommandTarget
	// ExpectedGeneration 期望的运行代次（>0；0 表示没有出示视图，拒收）。
	ExpectedGeneration uint64
	// Operator 谁在介入（必填）。
	Operator string
	// Basis 依据什么结论（必填）。
	Basis string
	// Note 结果摘要 / 备注（可空）。
	Note string
}

// Validate 判指令是否自洽。
//
// 判据：ID / 目标 RunID / Operator / Basis 非空；Type 在九类指令内；
// ExpectedGeneration >0；步骤级指令必须带 StepID。
func (c Command) Validate() error {
	if strings.TrimSpace(c.ID) == "" {
		return errors.New("controlplane: 指令缺 ID（重复投递无法判重）")
	}
	if !IsCommandType(c.Type) {
		return fmt.Errorf("controlplane: 指令种类 %q 不在九类指令内", string(c.Type))
	}
	if strings.TrimSpace(c.Target.RunID) == "" {
		return errors.New("controlplane: 指令缺目标 RunID")
	}
	if strings.TrimSpace(c.Operator) == "" || strings.TrimSpace(c.Basis) == "" {
		return errors.New("controlplane: 指令缺操作者或依据（没有留痕前提的介入无法回答谁依据什么改了状态）")
	}
	if c.ExpectedGeneration == 0 {
		return errors.New("controlplane: 指令缺期望代次（0 不是一次真实视图，乐观并发闸无从判定）")
	}
	if stepScoped(c.Type) && strings.TrimSpace(c.Target.StepID) == "" {
		return fmt.Errorf("controlplane: %s 指令必须绑定 StepID", string(c.Type))
	}
	return nil
}

// AuditEntry 把指令投影成一条留痕（Action 与九类指令同一份词表）。
func (c Command) AuditEntry() (AuditEntry, error) {
	if err := c.Validate(); err != nil {
		return AuditEntry{}, err
	}
	target := c.Target.RunID
	if strings.TrimSpace(c.Target.StepID) != "" {
		target += "/" + c.Target.StepID
	}
	return AuditEntry{
		Operator: c.Operator,
		Action:   Action(c.Type),
		Target:   target,
		Basis:    c.Basis,
		Detail:   c.Note,
	}, nil
}

// CommandSupport 执行体对九类指令的能力声明。
//
// 零值 = 全部不支持（fail-closed）：未声明的执行体不得被投递任何指令；
// 需要支持就显式打开。不支持时 Decide 返回 rejected_unsupported，宿主应
// 换执行体或显式降级，不允许「尽力而为」。
type CommandSupport struct {
	Pause     bool
	Resume    bool
	Cancel    bool
	Steer     bool
	Queue     bool
	Takeover  bool
	Retry     bool
	Reopen    bool
	RerunFrom bool
}

// FullCommandSupport 全支持的声明（参考实现/测试用）。
func FullCommandSupport() CommandSupport {
	return CommandSupport{
		Pause: true, Resume: true, Cancel: true, Steer: true, Queue: true,
		Takeover: true, Retry: true, Reopen: true, RerunFrom: true,
	}
}

// Supports 报告执行体是否声明支持该指令。
func (s CommandSupport) Supports(t CommandType) bool {
	switch t {
	case ActionPause:
		return s.Pause
	case ActionResume:
		return s.Resume
	case ActionCancel:
		return s.Cancel
	case ActionSteer:
		return s.Steer
	case ActionQueue:
		return s.Queue
	case ActionTakeover:
		return s.Takeover
	case ActionRetry:
		return s.Retry
	case ActionReopen:
		return s.Reopen
	case ActionRerunFrom:
		return s.RerunFrom
	default:
		return false
	}
}

// TargetState 裁决面看到的运行状态（由宿主按存储侧事实构造）。
type TargetState struct {
	// Generation 存储侧的当前代次（与指令的 ExpectedGeneration 比对）。
	Generation uint64
	// Terminal 运行是否已终局。
	Terminal bool
	// Cancelled 运行是否已取消（取消封口，任何指令都不再接受）。
	Cancelled bool
	// AtSafePoint 当前是否在安全点（已提交快照的步骤边界）。
	AtSafePoint bool
	// Duplicate 该指令 ID 是否已投递过。
	Duplicate bool
	// Fenced 指令出示的围栏令牌是否已失效。
	Fenced bool
}

// DecisionOutcome 指令裁决结果（原因必须可判，不笼统「失败」）。
type DecisionOutcome string

const (
	// DecisionAccepted 接受执行。
	DecisionAccepted DecisionOutcome = "accepted"
	// DecisionDeferredAtSafePoint 接受但需等下一个安全点（Pause 的收敛边界）。
	DecisionDeferredAtSafePoint DecisionOutcome = "deferred_at_safe_point"
	// DecisionRejectedFenced 围栏令牌已失效。
	DecisionRejectedFenced DecisionOutcome = "rejected_fenced"
	// DecisionRejectedCancelled 运行已取消（终局封口）。
	DecisionRejectedCancelled DecisionOutcome = "rejected_cancelled"
	// DecisionRejectedTerminal 运行已终局，且该指令不允许在终局上执行。
	DecisionRejectedTerminal DecisionOutcome = "rejected_terminal"
	// DecisionRejectedDuplicate 指令 ID 已投递过（幂等收手）。
	DecisionRejectedDuplicate DecisionOutcome = "rejected_duplicate"
	// DecisionRejectedStale 期望代次与存储当前代次不一致（视图过期）。
	DecisionRejectedStale DecisionOutcome = "rejected_stale"
	// DecisionRejectedUnsupported 执行体未声明支持该指令。
	DecisionRejectedUnsupported DecisionOutcome = "rejected_unsupported"
)

// Valid 裁决结果是否在词表内（与 decisionOutcomes 同源，不另写一份清单）。
func (o DecisionOutcome) Valid() bool { return slices.Contains(decisionOutcomes, o) }

// decisionOutcomes 裁决结果词表（唯一来源；AllDecisionOutcomes 的 backing）。
var decisionOutcomes = []DecisionOutcome{
	DecisionAccepted, DecisionDeferredAtSafePoint, DecisionRejectedFenced,
	DecisionRejectedCancelled, DecisionRejectedTerminal, DecisionRejectedDuplicate,
	DecisionRejectedStale, DecisionRejectedUnsupported,
}

// AllDecisionOutcomes 返回裁决结果词表（副本）。
func AllDecisionOutcomes() []DecisionOutcome { return slices.Clone(decisionOutcomes) }

// Decision 一条指令的裁决结论。
type Decision struct {
	// Outcome 结论（原因可判）。
	Outcome DecisionOutcome
	// Reason 人读说明（不得为空——拒绝必须能进报告）。
	Reason string
}

// Accepted 报告指令是否被接受（含「等安全点」——它已被接受，只是延后执行）。
func (d Decision) Accepted() bool {
	return d.Outcome == DecisionAccepted || d.Outcome == DecisionDeferredAtSafePoint
}

// Decide 裁决一条指令。
//
// 判据次序（先状态、后幂等、后并发、再能力、最后安全点）：
//
//  1. 围栏失效 ⇒ rejected_fenced（换当前令牌，别重发旧指令）；
//  2. 已取消 ⇒ rejected_cancelled（取消封口，任何指令都不再接受）；
//  3. 已终局且指令不允许终局 ⇒ rejected_terminal（需要 Reopen/RerunFrom）；
//  4. 指令 ID 已投递 ⇒ rejected_duplicate（幂等收手）；
//  5. 期望代次 ≠ 当前代次 ⇒ rejected_stale（重读视图再投递）；
//  6. 执行体未声明支持 ⇒ rejected_unsupported（换执行体或显式降级）；
//  7. Pause 不在安全点 ⇒ deferred_at_safe_point（等下一个已提交快照边界）；
//  8. 其余 ⇒ accepted。
//
// 次序是判据的一部分：同一条指令可能同时满足多种拒绝条件，先报哪一条
// 决定宿主去找谁（刷新令牌 / 重读视图 / 换执行体 / 重新开单）。
func Decide(state TargetState, support CommandSupport, cmd Command) (Decision, error) {
	if err := cmd.Validate(); err != nil {
		return Decision{}, err
	}
	reject := func(outcome DecisionOutcome, reason string) (Decision, error) {
		return Decision{Outcome: outcome, Reason: reason}, nil
	}
	switch {
	case state.Fenced:
		return reject(DecisionRejectedFenced, "controlplane: 指令出示的围栏令牌已失效（停手，按当前令牌重新投递）")
	case state.Cancelled:
		return reject(DecisionRejectedCancelled, "controlplane: 运行已取消（取消封口，任何指令都不再接受）")
	case state.Terminal && !terminalAllowed(cmd.Type):
		return reject(DecisionRejectedTerminal, "controlplane: 运行已终局；需要重开请用 reopen / rerun_from")
	case state.Duplicate:
		return reject(DecisionRejectedDuplicate, "controlplane: 指令 ID 已投递过（幂等收手，不重复执行）")
	case cmd.ExpectedGeneration != state.Generation:
		return reject(DecisionRejectedStale, fmt.Sprintf(
			"controlplane: 指令期望代次 %d 与当前代次 %d 不一致（视图过期，重读后再投递）",
			cmd.ExpectedGeneration, state.Generation))
	case !support.Supports(cmd.Type):
		return reject(DecisionRejectedUnsupported, fmt.Sprintf(
			"controlplane: 执行体未声明支持 %s 指令（换执行体或显式降级）", string(cmd.Type)))
	case cmd.Type == ActionPause && !state.AtSafePoint:
		return Decision{
			Outcome: DecisionDeferredAtSafePoint,
			Reason:  "controlplane: 暂停已接受，等下一个已提交快照的步骤边界收敛",
		}, nil
	default:
		return Decision{Outcome: DecisionAccepted, Reason: "controlplane: 指令接受"}, nil
	}
}
