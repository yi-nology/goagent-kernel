package sop

import (
	"sort"

	"github.com/oekit/pkg/errors"
)

// FailureAction 一次步骤失败后的处置动作（与 Step.FailurePolicy 同词表，
// 但多一个「重试」的运行时动作）。
type FailureAction string

const (
	// ActionRetry 换新 Attempt 重试。
	ActionRetry FailureAction = "retry"
	// ActionSkip 记 skipping（计完成），下游按依赖继续。
	ActionSkip FailureAction = "skip"
	// ActionAbort 中止整次运行。
	ActionAbort FailureAction = "abort"
	// ActionCompensate 走补偿（补偿动作由宿主装配）。
	ActionCompensate FailureAction = "compensate"
)

// failureActionAll 处置动作词表（判定与枚举同源）。
var failureActionAll = map[FailureAction]bool{
	ActionRetry:      true,
	ActionSkip:       true,
	ActionAbort:      true,
	ActionCompensate: true,
}

// Valid 报告动作是否在词表内。
func (a FailureAction) Valid() bool { return failureActionAll[a] }

// AllFailureActions 返回处置动作词表的全部取值（排序后的新切片）。
func AllFailureActions() []FailureAction {
	out := make([]FailureAction, 0, len(failureActionAll))
	for a := range failureActionAll {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// FailureDecision 一次失败裁决。
type FailureDecision struct {
	Action FailureAction `json:"action"`
	// Reason 机器可判的原因（进报告/事件）。
	Reason string `json:"reason"`
}

// DecideFailure 按步骤的失败策略裁决处置动作。
//
// attemptsUsed 是**已经用掉的尝试次数**（发生失败时 >= 1）。重试策略下：
// 还有额度 ⇒ ActionRetry；额度用尽 ⇒ ActionAbort（保守侧：不在没有声明
// 的情况下把失败当跳过）。策略零值 = abort。
//
// 本函数是纯判据：不执行、不铸造尝试号；下一 AttemptID 由宿主存储按围栏
// 口径铸造（见 RunState.BeginAttempt）。
func DecideFailure(step Step, attemptsUsed int) (FailureDecision, error) {
	if attemptsUsed < 1 {
		return FailureDecision{}, errors.Newf(
			"sop: 步骤 %s 的失败裁决缺尝试次数（attemptsUsed=%d，至少为 1）", step.ID, attemptsUsed)
	}
	if !step.FailurePolicy.Valid() && step.FailurePolicy != "" {
		return FailureDecision{}, errors.Newf(
			"sop: 步骤 %s 的失败策略不在词表内: %q", step.ID, string(step.FailurePolicy))
	}
	switch step.FailurePolicy.Effective() {
	case FailAbort:
		return FailureDecision{Action: ActionAbort, Reason: "策略 abort"}, nil
	case FailSkip:
		return FailureDecision{Action: ActionSkip, Reason: "策略 skip"}, nil
	case FailCompensate:
		return FailureDecision{Action: ActionCompensate, Reason: "策略 compensate"}, nil
	case FailRetry:
		maxAttempts := step.MaxAttempts
		if maxAttempts < 2 {
			return FailureDecision{}, errors.Newf(
				"sop: 步骤 %s 声明了 retry 但 MaxAttempts=%d（重试策略没有第二次尝试）",
				step.ID, maxAttempts)
		}
		if attemptsUsed < maxAttempts {
			return FailureDecision{Action: ActionRetry, Reason: "重试额度未用尽"}, nil
		}
		return FailureDecision{Action: ActionAbort, Reason: "重试额度已用尽（保守收敛为 abort）"}, nil
	default:
		return FailureDecision{}, errors.Newf("sop: 步骤 %s 的失败策略未实现", step.ID)
	}
}
