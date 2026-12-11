package runner

import (
	"slices"
	"strings"

	"github.com/oekit/pkg/errors"
)

// HeartbeatState 旧执行体的心跳观测（不是推断，是观测结果）。
type HeartbeatState string

const (
	// HeartbeatAlive 旧执行体仍存活（心跳新鲜）。
	HeartbeatAlive HeartbeatState = "heartbeat_alive"
	// HeartbeatExpired 心跳租约已过期（允许接管，但不等于旧执行体已停止）。
	HeartbeatExpired HeartbeatState = "heartbeat_expired"
	// HeartbeatUnknown 心跳状态未知（失联/探针不可达）：不得推断存活或停止。
	HeartbeatUnknown HeartbeatState = "heartbeat_unknown"
)

// heartbeatStates 心跳观测词表。
var heartbeatStates = []HeartbeatState{HeartbeatAlive, HeartbeatExpired, HeartbeatUnknown}

// Valid 报告心跳观测是否在词表内。
func (h HeartbeatState) Valid() bool { return slices.Contains(heartbeatStates, h) }

// AllHeartbeatStates 返回心跳观测词表的全部取值（新切片）。
func AllHeartbeatStates() []HeartbeatState { return slices.Clone(heartbeatStates) }

// EffectState 旧执行体的副作用观测（按幂等键/外部会话对账后的结论）。
type EffectState string

const (
	// EffectsNone 确认没有施加副作用。
	EffectsNone EffectState = "effects_none"
	// EffectsApplied 确认副作用已施加（接管后不得重置）。
	EffectsApplied EffectState = "effects_applied"
	// EffectsUnknown 无法确认是否已施加（必须先对账，不得盲目重做）。
	EffectsUnknown EffectState = "effects_unknown"
)

// effectStates 副作用观测词表。
var effectStates = []EffectState{EffectsNone, EffectsApplied, EffectsUnknown}

// Valid 报告副作用观测是否在词表内。
func (e EffectState) Valid() bool { return slices.Contains(effectStates, e) }

// AllEffectStates 返回副作用观测词表的全部取值（新切片）。
func AllEffectStates() []EffectState { return slices.Clone(effectStates) }

// TransferAction 执行权转移计划的下一个动作。
type TransferAction string

const (
	// TransferKeep 不转移（新旧执行体相同）。
	TransferKeep TransferAction = "transfer_keep"
	// TransferDirect 直接转移：新代次提交，旧代的迟到提交由 ownership 栅栏拒绝。
	TransferDirect TransferAction = "transfer_direct"
	// TransferReconcileFirst 先对账：心跳或副作用未知，先查外部真实状态。
	TransferReconcileFirst TransferAction = "transfer_reconcile_first"
	// TransferAdjudicateFirst 先裁决：对账仍无法确认副作用，交裁决方定论。
	TransferAdjudicateFirst TransferAction = "transfer_adjudicate_first"
	// TransferReject 不满足要求（能力/隔离/配额/亲和），不转移。
	TransferReject TransferAction = "transfer_reject"
)

// transferActions 转移动作词表。
var transferActions = []TransferAction{
	TransferKeep,
	TransferDirect,
	TransferReconcileFirst,
	TransferAdjudicateFirst,
	TransferReject,
}

// Valid 报告转移动作是否在词表内。
func (a TransferAction) Valid() bool { return slices.Contains(transferActions, a) }

// AllTransferActions 返回转移动作词表的全部取值（新切片）。
func AllTransferActions() []TransferAction { return slices.Clone(transferActions) }

// TransferInput 一次执行权转移的观测输入。
type TransferInput struct {
	// OldRunner 旧执行体标识。
	OldRunner string
	// NewRunner 新执行体标识。
	NewRunner string
	// OldEpoch 旧执行体持有的所有权代次（>0；由 ownership 铸造，这里只携带数值）。
	OldEpoch uint64
	// Heartbeat 旧执行体的心跳观测。
	Heartbeat HeartbeatState
	// Effects 旧执行体的副作用观测。
	Effects EffectState
	// Reconciled 是否已经完成一次对账（只影响 EffectsUnknown 的下一步）。
	Reconciled bool
	// NewDescriptor 新执行体的能力声明。
	NewDescriptor Descriptor
	// Requirements 本次执行的匹配要求。
	Requirements Requirements
	// Available 新执行体的实时可用量。
	Available Resources
}

// TransferDecision 执行权转移的判定结论。
type TransferDecision struct {
	// Action 下一步动作。
	Action TransferAction
	// RequiresFence 直接转移是否必须凭新代次栅栏旧提交。
	RequiresFence bool
	// Mismatches 能力匹配失败原因（Action=reject 时非空）。
	Mismatches []Mismatch
	// Reason 人读依据（为什么是这一步）。
	Reason string
}

// PlanTransfer 判执行权转移的下一步。
//
// 判据次序（写反的代价是「接管了一个可能还在跑、副作用未知的执行体」）：
//
//  1. 新执行体不满足要求 ⇒ reject（带四种可判原因）；
//  2. 新旧相同 ⇒ keep；
//  3. 心跳未知 ⇒ reconcile_first（不得推断旧执行体已停止）；
//  4. 副作用未知且未对账 ⇒ reconcile_first；
//  5. 副作用未知且对账后仍不确定 ⇒ adjudicate_first；
//  6. 其余 ⇒ transfer，且**必须**凭新代次栅栏旧提交（旧执行体可能仍在跑）。
//
// 纯函数：不调用 ownership 的转移接口、不铸造代次、不改变任何状态。
// 真正的两阶段转移与 Fence 仍归 ownership。
func PlanTransfer(in TransferInput) (TransferDecision, error) {
	if strings.TrimSpace(in.OldRunner) == "" {
		return TransferDecision{}, errors.Wrap(ErrMissingActorID, "转移输入缺旧执行体 ID")
	}
	if strings.TrimSpace(in.NewRunner) == "" {
		return TransferDecision{}, errors.Wrap(ErrMissingActorID, "转移输入缺新执行体 ID")
	}
	if in.OldEpoch == 0 {
		return TransferDecision{}, errors.Wrap(ErrMissingEpoch, "转移输入（0 不是一次真实授权）")
	}
	if !in.Heartbeat.Valid() {
		return TransferDecision{}, errors.Wrapf(ErrUnknownObservation, "心跳观测 %q", in.Heartbeat)
	}
	if !in.Effects.Valid() {
		return TransferDecision{}, errors.Wrapf(ErrUnknownObservation, "副作用观测 %q", in.Effects)
	}
	if err := in.NewDescriptor.Validate(); err != nil {
		return TransferDecision{}, err
	}
	if err := in.Requirements.Validate(); err != nil {
		return TransferDecision{}, err
	}
	if err := in.Available.Validate(); err != nil {
		return TransferDecision{}, errors.Wrap(err, "runner: 新执行体可用量")
	}

	verdict, err := Match(in.NewDescriptor, in.Requirements, in.Available)
	if err != nil {
		return TransferDecision{}, err
	}
	if !verdict.OK {
		return TransferDecision{
			Action:     TransferReject,
			Mismatches: verdict.Mismatches,
			Reason:     describeMismatches(in.NewRunner, verdict.Mismatches),
		}, nil
	}
	if in.OldRunner == in.NewRunner {
		return TransferDecision{Action: TransferKeep, Reason: "新旧执行体相同，无需转移"}, nil
	}
	if in.Heartbeat == HeartbeatUnknown {
		return TransferDecision{
			Action: TransferReconcileFirst,
			Reason: "旧执行体心跳未知：接管前必须对账，不得推断其已停止",
		}, nil
	}
	if in.Effects == EffectsUnknown {
		if !in.Reconciled {
			return TransferDecision{
				Action: TransferReconcileFirst,
				Reason: "副作用状态未知：先按幂等键/外部会话对账，不得盲目重做",
			}, nil
		}
		return TransferDecision{
			Action: TransferAdjudicateFirst,
			Reason: "对账后副作用仍未确认：交裁决方定论（adjudicate），不得自动重试",
		}, nil
	}
	reason := "心跳已过期，允许接管"
	if in.Heartbeat == HeartbeatAlive {
		reason = "旧执行体仍存活：执行权转移后凭新代次栅栏其迟到提交"
	}
	if in.Effects == EffectsApplied {
		reason += "；副作用已施加，接管后不得重置（重新执行须走显式授权/对账）"
	}
	return TransferDecision{Action: TransferDirect, RequiresFence: true, Reason: reason}, nil
}
