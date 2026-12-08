package sop

import (
	"encoding/json"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/artifact"
)

// K-03 的哨兵错误。
var (
	// ErrMissingInput 某步骤的输入产物引用不在 current 集里（无法判定是否陈旧）。
	ErrMissingInput = errors.New("sop: 缺少判定失效所需的输入产物引用")
	// ErrApprovalStale 审批绑定的不是当前 Attempt（旧审批/已完成 Gate）。
	ErrApprovalStale = errors.New("sop: 审批已过期（Attempt 已换代或 Gate 已完成）")
	// ErrApprovalInputChanged 审批绑定的输入摘要与当前输入不一致（旧审批不能授权新内容）。
	ErrApprovalInputChanged = errors.New("sop: 审批绑定的输入已变化（旧审批不能授权新内容）")
	// ErrRerunUnauthorized 带外部副作用的步骤重跑缺少授权/对账。
	ErrRerunUnauthorized = errors.New("sop: 带外部副作用的步骤重跑缺少授权或对账")
)

// InvalidateOptions 失效传播的选项。
type InvalidateOptions struct {
	// LegacyUnrecorded 无产物记录的已完成步骤是否跳过（true = 旧状态兼容，
	// 不判它；false = fail-closed，无法判定就进 Run 集）。默认 false。
	LegacyUnrecorded bool
}

// Invalidate 按**当前产物引用**判定已完成步骤是否失效，并把失效按依赖闭包
// 传播到下游；未受影响的并行分支保留。
//
// current 是各步骤**当前**产出的权威引用集（步骤 ID → 引用）。判据：
//   - 已完成步骤有记录 ⇒ 逐条比对记录里的输入引用与 current；任一不同/缺失
//     ⇒ 失效；
//   - 记录里带自身输出 ⇒ 自身的输出也必须是 current 里的那一版，否则失效
//     （产物被外部覆盖，本步骤的结论不再对应被消费的内容）；
//   - 无记录 ⇒ 默认 fail-closed 失效（LegacyUnrecorded=true 才跳过）；
//   - 失效步骤的全部下游（含条件跳过）一并失效——它们的结论建立在旧输入上。
//
// 返回失效步骤（按版本顺序）与移除了失效项的新状态。已施加的仓外副作用
// **不因失效被重置**：重跑仍要过 CheckRerun 的授权/对账判据。
func Invalidate(v *Version, state RunState, current map[StepID]artifact.Ref, opts InvalidateOptions) (RunState, []StepID, error) {
	if v == nil {
		return RunState{}, nil, errors.New("sop: 失效判定缺版本（nil Version）")
	}
	if err := state.Validate(v); err != nil {
		return RunState{}, nil, err
	}
	invalid := make(map[StepID]bool)
	for _, s := range v.steps {
		if !state.IsDone(s.ID) || state.IsSkipped(s.ID) {
			continue // 未完成/已跳过：条件跳过由下游级联处理
		}
		rec, ok := state.Records[s.ID]
		if !ok {
			if !opts.LegacyUnrecorded {
				invalid[s.ID] = true
			}
			continue
		}
		if recordStale(s, state, rec, current) {
			invalid[s.ID] = true
		}
	}
	// 依赖闭包传播：失效步骤的所有下游（无论是否已跳过）一并失效。
	reverse := make(map[StepID][]StepID, v.Len())
	for _, s := range v.steps {
		for _, dep := range s.EffectiveDeps() {
			reverse[dep] = append(reverse[dep], s.ID)
		}
	}
	queue := make([]StepID, 0, len(invalid))
	for id := range invalid {
		queue = append(queue, id)
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, next := range reverse[id] {
			if !state.IsDone(next) || invalid[next] {
				continue
			}
			invalid[next] = true
			queue = append(queue, next)
		}
	}
	out := state.Clone()
	kept := out.Done[:0]
	for _, id := range out.Done {
		if !invalid[id] {
			kept = append(kept, id)
		}
	}
	out.Done = kept
	keptSkip := out.Skipped[:0]
	for _, id := range out.Skipped {
		if !invalid[id] {
			keptSkip = append(keptSkip, id)
		}
	}
	out.Skipped = keptSkip
	var order []StepID
	for _, s := range v.steps {
		if invalid[s.ID] {
			order = append(order, s.ID)
		}
	}
	return out, order, nil
}

// recordStale 判一条记录相对 current 是否失效。
//
// 防御纵深（issue #612）：除逐条核对 rec.Inputs 与 rec.Output 外，还校验步骤的
// 每个未跳过 EffectiveDeps 是否均已出现在 rec.Inputs 中——即使旧快照/手构状态绕过
// CompleteStepWithResult 留下部分记录，判定侧也按 fail-closed 失效处理。
func recordStale(step Step, state RunState, rec StepRecord, current map[StepID]artifact.Ref) bool {
	for _, dep := range step.EffectiveDeps() {
		if state.IsSkipped(dep) {
			continue
		}
		if _, recorded := rec.Inputs[dep]; !recorded {
			return true // 部分记录漏记有效前驱：fail-closed
		}
	}
	for dep, used := range rec.Inputs {
		cur, ok := current[dep]
		if !ok {
			return true // 无法判定：fail-closed
		}
		if cur.ID != used.ID || !cur.Digest.Equal(used.Digest) {
			return true
		}
	}
	if rec.Output != nil {
		cur, ok := current[step.ID]
		if !ok {
			return true
		}
		if cur.ID != rec.Output.ID || !cur.Digest.Equal(rec.Output.Digest) {
			return true
		}
	}
	return false
}

// InputDigest 计算一个步骤**输入集**的稳定摘要（审批版本绑定的锚点）。
//
// 输入集 = 该步骤全部有效前驱的当前产物引用，按步骤 ID 排序后规范化 JSON
// 再 sha256。current 缺任一前驱 ⇒ ErrMissingInput（不猜）。
func InputDigest(v *Version, step StepID, current map[StepID]artifact.Ref) (artifact.Digest, error) {
	s, ok := v.Step(step)
	if !ok {
		return artifact.Digest{}, errors.Wrapf(ErrUnknownStep, "步骤 %s 不在版本内", step)
	}
	type pair struct {
		Step   string `json:"step"`
		ID     string `json:"id"`
		Digest string `json:"digest"`
	}
	pairs := make([]pair, 0)
	for _, dep := range s.EffectiveDeps() {
		ref, ok := current[dep]
		if !ok {
			return artifact.Digest{}, errors.Wrapf(ErrMissingInput,
				"步骤 %s 的输入 %s 没有当前产物引用", step, dep)
		}
		if err := ref.Validate(); err != nil {
			return artifact.Digest{}, errors.Wrap(err, "sop: 输入产物引用", "step", string(step), "input", string(dep))
		}
		pairs = append(pairs, pair{Step: string(dep), ID: ref.ID, Digest: ref.Digest.String()})
	}
	raw, err := json.Marshal(pairs)
	if err != nil {
		return artifact.Digest{}, errors.Wrap(err, "sop: 输入摘要序列化失败")
	}
	return artifact.NewDigest(raw), nil
}

// ApprovalBinding 一次人工审批的版本绑定：Gate + Attempt + 被审批输入的摘要。
type ApprovalBinding struct {
	Gate    StepID          `json:"gate"`
	Attempt AttemptID       `json:"attempt"`
	Input   artifact.Digest `json:"input"`
}

// Validate 判绑定是否自洽。
func (b ApprovalBinding) Validate() error {
	if b.Gate == "" {
		return errors.New("sop: 审批绑定缺 Gate")
	}
	if b.Attempt == 0 {
		return errors.New("sop: 审批绑定缺 AttemptID（0 不是一次真实尝试）")
	}
	if err := b.Input.Validate(); err != nil {
		return errors.Wrap(err, "sop: 审批绑定输入摘要")
	}
	return nil
}

// CheckApproval 判一份审批是否仍能授权当前 Gate：
//   - Gate 必须是人工闸节点；
//   - Attempt 必须是该 Gate 的当前尝试，且 Gate 未完成（否则 ErrApprovalStale）；
//   - 绑定输入摘要必须等于当前输入集摘要（否则 ErrApprovalInputChanged）。
func CheckApproval(v *Version, state RunState, binding ApprovalBinding, current map[StepID]artifact.Ref) error {
	if err := binding.Validate(); err != nil {
		return err
	}
	if err := state.Validate(v); err != nil {
		return err
	}
	gate, ok := v.Step(binding.Gate)
	if !ok {
		return errors.Wrapf(ErrUnknownStep, "审批绑定的 Gate %s 不在版本内", binding.Gate)
	}
	if gate.Kind != KindHumanGate {
		return errors.Newf("sop: 审批绑定的步骤 %s 不是人工闸节点", binding.Gate)
	}
	if state.AttemptOf(binding.Gate) != binding.Attempt || state.IsDone(binding.Gate) {
		return errors.Wrapf(ErrApprovalStale,
			"Gate %s 当前 Attempt=%d（已完成=%v），审批绑定 Attempt=%d",
			binding.Gate, state.AttemptOf(binding.Gate), state.IsDone(binding.Gate), binding.Attempt)
	}
	got, err := InputDigest(v, binding.Gate, current)
	if err != nil {
		return err
	}
	if !got.Equal(binding.Input) {
		return errors.Wrapf(ErrApprovalInputChanged,
			"Gate %s 的输入摘要期望 %s，当前 %s", binding.Gate, binding.Input, got)
	}
	return nil
}

// RerunAuth 重跑授权档位。零值 = 未授权。
type RerunAuth string

const (
	// RerunNone 未授权（零值）。
	RerunNone RerunAuth = ""
	// RerunAuthorized 宿主显式授权重跑。
	RerunAuthorized RerunAuth = "authorized"
	// RerunReconciled 已按幂等键/外部会话对账（确认旧副作用状态）后重跑。
	RerunReconciled RerunAuth = "reconciled"
)

// Valid 报告授权档位是否在词表内。
func (a RerunAuth) Valid() bool {
	switch a {
	case RerunNone, RerunAuthorized, RerunReconciled:
		return true
	default:
		return false
	}
}

// AllRerunAuths 返回授权档位词表（新切片）。
func AllRerunAuths() []RerunAuth { return []RerunAuth{RerunNone, RerunAuthorized, RerunReconciled} }

// CheckRerun 判一次重跑是否被允许：
//   - 步骤不声明外部副作用 ⇒ 任何档位都允许；
//   - 声明了外部副作用 ⇒ 必须 authorized 或 reconciled；零值/词表外一律拒绝。
//
// 重跑**不重置**已施加的仓外副作用；本函数只判「重做前有没有授权/对账」。
func CheckRerun(step Step, auth RerunAuth) error {
	if !step.ExternalSideEffect {
		return nil
	}
	if !auth.Valid() {
		return errors.Newf("sop: 步骤 %s 的重跑授权 %q 不在词表内", step.ID, string(auth))
	}
	switch auth {
	case RerunAuthorized, RerunReconciled:
		return nil
	default:
		return errors.Wrapf(ErrRerunUnauthorized,
			"步骤 %s 声明了外部副作用，重跑必须先授权或对账", step.ID)
	}
}
