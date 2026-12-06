package sop

import (
	"sort"
	"strings"

	"github.com/oekit/pkg/errors"
)

// DefinitionID 一个 SOP 定义的稳定标识（业务上的「这套流程」）。
type DefinitionID string

// VersionID 一次不可变版本的标识（同一 Definition 下由宿主给定，只增不改）。
type VersionID string

// RunID 一次运行的稳定标识。
type RunID string

// StepID 步骤标识（版本内唯一）。
type StepID string

// AttemptID 一次步骤尝试的标识。重试与接管**必须换代**。
//
// 它与围栏令牌同源铸造（taskboard.Fence / handoff.Epoch）：调用方不得自增、
// 不得补号——自己补的号与存储铸的令牌对不上，迟到的结果就无法被条件拒绝。
// 本包只做「单调 + 归属」判据，不铸造号（铸造归宿主存储）。
type AttemptID uint64

// NodeKind 节点类别。五类是公共契约，宿主按类别装配执行体。
type NodeKind string

const (
	// KindAgent 原生 Agent 节点（模型自主回合链）。
	KindAgent NodeKind = "agent"
	// KindExternalExecutor 外部执行器节点（Harness / 远程 Runner）。
	KindExternalExecutor NodeKind = "external-executor"
	// KindScript 脚本节点（宿主注入的确定性函数）。
	KindScript NodeKind = "script"
	// KindHumanGate 人工闸节点（挂起等决策）。
	KindHumanGate NodeKind = "human-gate"
	// KindSubWorkflow 子流程节点（引用另一份版本化定义）。
	KindSubWorkflow NodeKind = "sub-workflow"
)

// nodeKindAll 节点类别词表（判定与枚举的同一张表）。
var nodeKindAll = map[NodeKind]bool{
	KindAgent:            true,
	KindExternalExecutor: true,
	KindScript:           true,
	KindHumanGate:        true,
	KindSubWorkflow:      true,
}

// Valid 报告节点类别是否在词表内（读 nodeKindAll，与枚举出口同源）。
func (k NodeKind) Valid() bool { return nodeKindAll[k] }

// AllNodeKinds 返回节点类别词表的全部取值（排序后的新切片）。
func AllNodeKinds() []NodeKind {
	out := make([]NodeKind, 0, len(nodeKindAll))
	for k := range nodeKindAll {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// FailurePolicy 节点失败策略。零值 = abort（保守侧缺省）。
type FailurePolicy string

const (
	// FailRetry 重试：按 Step.MaxAttempts 重试，用尽后按 abort 收敛。
	FailRetry FailurePolicy = "retry"
	// FailSkip 失败记为该步骤 skipped（计完成），下游按依赖决定是否继续。
	FailSkip FailurePolicy = "skip"
	// FailAbort 失败即中止整次运行（默认）。
	FailAbort FailurePolicy = "abort"
	// FailCompensate 失败走补偿（补偿动作由宿主装配；契约层只给出口）。
	FailCompensate FailurePolicy = "compensate"
)

// failurePolicyAll 失败策略词表（判定与枚举同源）。
var failurePolicyAll = map[FailurePolicy]bool{
	FailRetry:      true,
	FailSkip:       true,
	FailAbort:      true,
	FailCompensate: true,
}

// Valid 报告策略是否在词表内（空串不在词表内，见 Effective）。
func (p FailurePolicy) Valid() bool { return failurePolicyAll[p] }

// Effective 取生效策略：零值 = FailAbort。
func (p FailurePolicy) Effective() FailurePolicy {
	if p == "" {
		return FailAbort
	}
	return p
}

// AllFailurePolicies 返回失败策略词表的全部取值（排序后的新切片）。
func AllFailurePolicies() []FailurePolicy {
	out := make([]FailurePolicy, 0, len(failurePolicyAll))
	for p := range failurePolicyAll {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// VersionRef 一个不可变版本的引用（子流程 / 审批 / 运行绑定用）。
type VersionRef struct {
	Definition DefinitionID `json:"definition"`
	Version    VersionID    `json:"version"`
	// Digest 定义内容的稳定摘要；空 = 调用方没有携带摘要（引用仍可用，
	// 但无法在读取时自证内容未变）。
	Digest string `json:"digest,omitempty"`
}

// Validate 判引用是否自洽。
func (r VersionRef) Validate() error {
	if strings.TrimSpace(string(r.Definition)) == "" {
		return errors.New("sop: 版本引用缺少 DefinitionID")
	}
	if strings.TrimSpace(string(r.Version)) == "" {
		return errors.New("sop: 版本引用缺少 VersionID")
	}
	return nil
}

// OutputRef 对上游步骤输出的引用。
type OutputRef struct {
	Step StepID `json:"step"`
	Name string `json:"name"`
}

// InputRef 一条命名输入：从哪个上游输出取值，是否必需。
type InputRef struct {
	Name     string    `json:"name"`
	From     OutputRef `json:"from"`
	Required bool      `json:"required,omitempty"`
}

// Step 一个节点的公共契约。
type Step struct {
	ID    StepID   `json:"id"`
	Label string   `json:"label,omitempty"`
	Kind  NodeKind `json:"kind"`
	// DependsOn 显式前驱；Inputs 引用的上游自动并入（引用即依赖）。
	DependsOn []StepID `json:"depends_on,omitempty"`
	// Isolated 显式无前驱（与 DependsOn 互斥）。
	Isolated bool `json:"isolated,omitempty"`
	// Inputs 输入引用（不承载内容）。
	Inputs []InputRef `json:"inputs,omitempty"`
	// Outputs 输出名（不承载内容；运行时按键产出）。
	Outputs []string `json:"outputs,omitempty"`
	// When 条件引用（不内嵌 DSL）：空 = 总是执行；非空 = 宿主解析该引用，
	// 未选中 ⇒ 该步骤确定性跳过（计完成）。
	When string `json:"when,omitempty"`
	// FailurePolicy 失败策略；零值 = abort。
	FailurePolicy FailurePolicy `json:"failure_policy,omitempty"`
	// MaxAttempts 总尝试次数（0/1 = 一次）；FailRetry 要求 >= 2。
	MaxAttempts int `json:"max_attempts,omitempty"`
	// Executor 执行体标识（宿主自定词表；本包只携带不解释）。
	Executor string `json:"executor,omitempty"`
	// ExternalSideEffect 该步骤是否可能施加**仓外、不可回滚**的副作用。
	// true 时重跑必须带授权/对账（CheckRerun），不允许「重开即重做」。
	ExternalSideEffect bool `json:"external_side_effect,omitempty"`
	// Sub 子流程引用（仅 KindSubWorkflow；其余类别必须为空）。
	Sub *VersionRef `json:"sub,omitempty"`
}

// Validate 判单个节点是否自洽（不做图级校验）。
func (s Step) Validate() error {
	if strings.TrimSpace(string(s.ID)) == "" {
		return errors.New("sop: 步骤 ID 不能为空")
	}
	if !s.Kind.Valid() {
		return errors.Newf("sop: 步骤 %s 的类别不在词表内: %q", s.ID, string(s.Kind))
	}
	if s.Isolated && len(s.DependsOn) > 0 {
		return errors.Newf("sop: 步骤 %s 同时声明了 Isolated 与 DependsOn", s.ID)
	}
	if s.FailurePolicy != "" && !s.FailurePolicy.Valid() {
		return errors.Newf("sop: 步骤 %s 的失败策略不在词表内: %q", s.ID, string(s.FailurePolicy))
	}
	if s.MaxAttempts < 0 {
		return errors.Newf("sop: 步骤 %s 的最大尝试次数不能为负: %d", s.ID, s.MaxAttempts)
	}
	if s.FailurePolicy == FailRetry && s.MaxAttempts < 2 {
		return errors.Newf("sop: 步骤 %s 声明了 retry 但 MaxAttempts < 2（重试策略没有第二次尝试）", s.ID)
	}
	if strings.TrimSpace(s.When) != "" && strings.ContainsAny(s.When, "\n\r") {
		return errors.Newf("sop: 步骤 %s 的 When 是引用而不是 DSL（不得内嵌换行表达式）", s.ID)
	}
	if s.Kind == KindSubWorkflow {
		if s.Sub == nil {
			return errors.Newf("sop: 子流程节点 %s 缺少 Sub 引用", s.ID)
		}
		if err := s.Sub.Validate(); err != nil {
			return errors.Wrap(err, "sop: 子流程引用非法", "step", string(s.ID))
		}
	} else if s.Sub != nil {
		return errors.Newf("sop: 步骤 %s 不是子流程节点却带了 Sub 引用", s.ID)
	}
	seenIn := make(map[string]bool, len(s.Inputs))
	for _, in := range s.Inputs {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			return errors.Newf("sop: 步骤 %s 有空的输入名", s.ID)
		}
		if seenIn[name] {
			return errors.Newf("sop: 步骤 %s 的输入名重复: %s", s.ID, name)
		}
		seenIn[name] = true
		if strings.TrimSpace(string(in.From.Step)) == "" || strings.TrimSpace(in.From.Name) == "" {
			return errors.Newf("sop: 步骤 %s 的输入 %s 引用不完整", s.ID, name)
		}
		if in.From.Step == s.ID {
			return errors.Newf("sop: 步骤 %s 的输入 %s 引用了自己的输出", s.ID, name)
		}
	}
	seenOut := make(map[string]bool, len(s.Outputs))
	for _, out := range s.Outputs {
		name := strings.TrimSpace(out)
		if name == "" {
			return errors.Newf("sop: 步骤 %s 有空的输出名", s.ID)
		}
		if seenOut[name] {
			return errors.Newf("sop: 步骤 %s 的输出名重复: %s", s.ID, name)
		}
		seenOut[name] = true
	}
	return nil
}

// EffectiveDeps 显式前驱 ∪ 输入引用（排序去重）。
func (s Step) EffectiveDeps() []StepID {
	set := make(map[StepID]bool, len(s.DependsOn)+len(s.Inputs))
	for _, dep := range s.DependsOn {
		if strings.TrimSpace(string(dep)) != "" {
			set[dep] = true
		}
	}
	for _, in := range s.Inputs {
		if strings.TrimSpace(string(in.From.Step)) != "" {
			set[in.From.Step] = true
		}
	}
	out := make([]StepID, 0, len(set))
	for dep := range set {
		out = append(out, dep)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Version 一个不可变的 SOP 版本。只能由 NewVersion 构造；步骤按 ID 规范排序。
type Version struct {
	definition DefinitionID
	version    VersionID
	digest     string
	steps      []Step
	index      map[StepID]int
}

// NewVersion 校验并冻结一份版本（装配期 fail fast）。
//
// 规范化的三件事：步骤按 ID 排序（计划与摘要不受输入顺序影响）、依赖与输入
// 排序去重、输出名排序去重。校验三件事：ID 唯一、依赖/引用存在且无环、类别
// 专属字段自洽。
func NewVersion(def DefinitionID, ver VersionID, steps []Step) (*Version, error) {
	if strings.TrimSpace(string(def)) == "" {
		return nil, errors.New("sop: 版本缺少 DefinitionID")
	}
	if strings.TrimSpace(string(ver)) == "" {
		return nil, errors.New("sop: 版本缺少 VersionID")
	}
	if len(steps) == 0 {
		return nil, errors.New("sop: 版本没有任何步骤（空定义不是一份可执行的流程）")
	}
	norm := make([]Step, 0, len(steps))
	index := make(map[StepID]int, len(steps))
	for _, raw := range steps {
		s := normalizeStep(raw)
		if err := s.Validate(); err != nil {
			return nil, err
		}
		if _, dup := index[s.ID]; dup {
			return nil, errors.Newf("sop: 步骤 ID 重复: %s", s.ID)
		}
		index[s.ID] = len(norm)
		norm = append(norm, s)
	}
	sort.Slice(norm, func(i, j int) bool { return norm[i].ID < norm[j].ID })
	for i := range index {
		index[i] = -1 // 排序后重建
	}
	for i, s := range norm {
		index[s.ID] = i
	}
	if err := validateGraph(norm, index); err != nil {
		return nil, err
	}
	v := &Version{definition: def, version: ver, steps: norm, index: index}
	digest, err := computeDigest(def, ver, norm)
	if err != nil {
		return nil, err
	}
	v.digest = digest
	return v, nil
}

// Definition 定义标识。
func (v *Version) Definition() DefinitionID { return v.definition }

// ID 版本标识。
func (v *Version) ID() VersionID { return v.version }

// Digest 内容摘要（sha256 hex）。
func (v *Version) Digest() string { return v.digest }

// Ref 版本引用。
func (v *Version) Ref() VersionRef {
	return VersionRef{Definition: v.definition, Version: v.version, Digest: v.digest}
}

// Len 步骤数。
func (v *Version) Len() int { return len(v.steps) }

// Steps 返回步骤（深拷贝，调用方改写不影响版本）。
func (v *Version) Steps() []Step {
	out := make([]Step, len(v.steps))
	for i, s := range v.steps {
		out[i] = cloneStep(s)
	}
	return out
}

// Step 按 ID 取步骤（深拷贝）。
func (v *Version) Step(id StepID) (Step, bool) {
	i, ok := v.index[id]
	if !ok {
		return Step{}, false
	}
	return cloneStep(v.steps[i]), true
}
