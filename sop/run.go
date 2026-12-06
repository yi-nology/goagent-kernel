package sop

import (
	"strings"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/contract"
)

// 哨兵错误。判定一律走 errors.Is。
var (
	// ErrVersionMismatch 运行状态绑定的版本与传入的版本不一致（换图/版本
	// 升级不得作用到在跑实例——用原版本重判，或显式新开 Run）。
	ErrVersionMismatch = errors.New("sop: 运行状态与版本不匹配")
	// ErrStaleAttempt 结果所属的尝试不是该步骤的当前尝试（迟到/重复结果）。
	ErrStaleAttempt = errors.New("sop: 尝试已过期（结果不属于当前 Attempt）")
	// ErrAttemptNotMonotonic 新尝试号没有严格大于已记录的尝试号。
	ErrAttemptNotMonotonic = errors.New("sop: 尝试号必须严格递增")
	// ErrStepDone 步骤已完成（重复提交结果 / 未重开就再次尝试）。
	ErrStepDone = errors.New("sop: 步骤已完成")
	// ErrUnknownStep 步骤不在版本内。
	ErrUnknownStep = errors.New("sop: 版本内没有该步骤")
)

// RunState 一次运行的契约状态：版本绑定 + 完成集 + 在途尝试归属。
//
// Attempts 记录每个步骤**当前（或最后）的尝试号**。它是进程重启后判定
// 「迟到的旧 Attempt 结果」的唯一锚点：快照连同 Attempts 一起持久化，重启后
// 同一 Step 的旧 AttemptID 与记录不符 ⇒ ErrStaleAttempt。
type RunState struct {
	RunID string `json:"run_id"`
	// Definition / Version / VersionDigest 运行绑定的不可变版本。
	Definition    DefinitionID `json:"definition"`
	Version       VersionID    `json:"version"`
	VersionDigest string       `json:"version_digest,omitempty"`
	// Status contract 状态词表（created / running / waiting_approval / …）。
	Status string `json:"status,omitempty"`
	// Done 已完成步骤（含条件跳过；顺序不参与判定）。
	Done []StepID `json:"done,omitempty"`
	// Skipped 其中**确定性跳过**的步骤（条件未选中 / 上游全跳过）。
	// 与 Done 分开记：下游自动跳过判据必须区分「执行成功」与「跳过」——
	// 把已成功的前驱当跳过会让依赖它的步骤被误跳过。
	Skipped []StepID `json:"skipped,omitempty"`
	// Attempts 步骤 → 当前/最后尝试号（0 不出现）。
	Attempts map[StepID]AttemptID `json:"attempts,omitempty"`
	// Records 步骤 → 完成时使用的产物引用（K-03 失效传播的判据）。
	// 无记录 = 无法判定输入版本；Invalidate 默认按 fail-closed 处理。
	Records map[StepID]StepRecord `json:"records,omitempty"`
}

// NewRunState 开始一次运行：绑定版本、状态置 created。
func NewRunState(v *Version, runID string) (RunState, error) {
	if v == nil {
		return RunState{}, errors.New("sop: 开始运行缺版本（nil Version）")
	}
	if strings.TrimSpace(runID) == "" {
		return RunState{}, errors.New("sop: 开始运行缺 RunID（空 ID 无法恢复）")
	}
	return RunState{
		RunID:         runID,
		Definition:    v.Definition(),
		Version:       v.ID(),
		VersionDigest: v.Digest(),
		Status:        contract.StatusCreated,
		Attempts:      map[StepID]AttemptID{},
		Records:       map[StepID]StepRecord{},
	}, nil
}

// Clone 深拷贝（Done / Attempts 换底层容器）。
func (s RunState) Clone() RunState {
	out := s
	out.Done = append([]StepID(nil), s.Done...)
	out.Skipped = append([]StepID(nil), s.Skipped...)
	if s.Attempts != nil {
		out.Attempts = make(map[StepID]AttemptID, len(s.Attempts))
		for k, v := range s.Attempts {
			out.Attempts[k] = v
		}
	}
	if s.Records != nil {
		out.Records = make(map[StepID]StepRecord, len(s.Records))
		for k, v := range s.Records {
			out.Records[k] = v.clone()
		}
	}
	return out
}

// Validate 判状态与版本是否自洽。
func (s RunState) Validate(v *Version) error {
	if v == nil {
		return errors.New("sop: 校验运行状态缺版本（nil Version）")
	}
	if strings.TrimSpace(s.RunID) == "" {
		return errors.New("sop: 运行状态缺 RunID")
	}
	if err := s.BoundTo(v); err != nil {
		return err
	}
	done := make(map[StepID]bool, len(s.Done))
	for _, id := range s.Done {
		if _, ok := v.Step(id); !ok {
			return errors.Newf("sop: 完成集含版本外步骤: %s", id)
		}
		if done[id] {
			return errors.Newf("sop: 完成集含重复步骤: %s", id)
		}
		done[id] = true
	}
	skipped := make(map[StepID]bool, len(s.Skipped))
	for _, id := range s.Skipped {
		if _, ok := v.Step(id); !ok {
			return errors.Newf("sop: 跳过集含版本外步骤: %s", id)
		}
		if !done[id] {
			return errors.Newf("sop: 跳过集含未完成步骤: %s（跳过必须同时计入 Done）", id)
		}
		if skipped[id] {
			return errors.Newf("sop: 跳过集含重复步骤: %s", id)
		}
		skipped[id] = true
	}
	for id, attempt := range s.Attempts {
		if _, ok := v.Step(id); !ok {
			return errors.Newf("sop: 尝试记录含版本外步骤: %s", id)
		}
		if attempt == 0 {
			return errors.Newf("sop: 步骤 %s 的尝试号为 0（0 不是一次真实尝试）", id)
		}
	}
	for id, rec := range s.Records {
		if _, ok := v.Step(id); !ok {
			return errors.Newf("sop: 产物记录含版本外步骤: %s", id)
		}
		if err := rec.Validate(v, id); err != nil {
			return err
		}
	}
	return nil
}

// BoundTo 判状态绑定的版本是否就是 v（含摘要；空摘要 = 旧快照，不比对摘要）。
func (s RunState) BoundTo(v *Version) error {
	if v == nil {
		return errors.New("sop: 版本比对缺版本（nil Version）")
	}
	if s.Definition != v.Definition() || s.Version != v.ID() {
		return errors.Wrapf(ErrVersionMismatch,
			"运行 %s 绑定 %s@%s，当前传入 %s@%s",
			s.RunID, s.Definition, s.Version, v.Definition(), v.ID())
	}
	if s.VersionDigest != "" && s.VersionDigest != v.Digest() {
		return errors.Wrapf(ErrVersionMismatch,
			"运行 %s 的版本摘要与当前版本不一致（同名版本内容已变）", s.RunID)
	}
	return nil
}

// AttemptOf 读步骤当前/最后尝试号（无记录 0）。
func (s RunState) AttemptOf(step StepID) AttemptID {
	return s.Attempts[step]
}

// BeginAttempt 登记一次新尝试：尝试号必须严格递增，步骤不得已完成。
//
// 尝试号由宿主存储铸造（taskboard.Fence / handoff.Epoch），本方法只判
// 单调与归属，不铸造、不补号。
func (s RunState) BeginAttempt(v *Version, step StepID, attempt AttemptID) (RunState, error) {
	if err := s.Validate(v); err != nil {
		return RunState{}, err
	}
	if _, ok := v.Step(step); !ok {
		return RunState{}, errors.Wrapf(ErrUnknownStep, "步骤 %s 不在版本 %s@%s 内", step, v.Definition(), v.ID())
	}
	if attempt == 0 {
		return RunState{}, errors.Newf("sop: 步骤 %s 的尝试号不能为 0", step)
	}
	if s.IsDone(step) {
		return RunState{}, errors.Wrapf(ErrStepDone, "步骤 %s 已完成，重跑前必须先 Reopen", step)
	}
	if prev := s.AttemptOf(step); attempt <= prev {
		return RunState{}, errors.Wrapf(ErrAttemptNotMonotonic,
			"步骤 %s 的尝试号 %d 未大于已记录的 %d", step, attempt, prev)
	}
	out := s.Clone()
	if out.Attempts == nil {
		out.Attempts = map[StepID]AttemptID{}
	}
	out.Attempts[step] = attempt
	return out, nil
}

// AcceptResult 判一份结果是否属于该步骤的当前尝试。
//
// 步骤已完成 ⇒ ErrStepDone（重复结果）；当前尝试号不符 ⇒ ErrStaleAttempt
// （迟到的旧 Attempt）。这是 Attempt 层的陈旧拒收判据，不替代副作用闸。
func (s RunState) AcceptResult(step StepID, attempt AttemptID) error {
	if s.IsDone(step) {
		return errors.Wrapf(ErrStepDone, "步骤 %s 已完成，结果不再接受", step)
	}
	cur := s.AttemptOf(step)
	if cur == 0 || attempt != cur {
		return errors.Wrapf(ErrStaleAttempt,
			"步骤 %s 当前尝试为 %d，收到 %d", step, cur, attempt)
	}
	return nil
}

// CompleteStep 收口一次尝试：校验归属 → 记完成（尝试记录保留，供换代判据）。
func (s RunState) CompleteStep(v *Version, step StepID, attempt AttemptID) (RunState, error) {
	if err := s.Validate(v); err != nil {
		return RunState{}, err
	}
	if err := s.AcceptResult(step, attempt); err != nil {
		return RunState{}, err
	}
	out := s.Clone()
	out.Done = append(out.Done, step)
	return out, nil
}

// MarkSkipped 记一个步骤为确定性跳过（条件未选中 / 上游全跳过）。
//
// 跳过计完成（与 checkpoint 的 Done 口径一致），但**不产生 Attempt**
// （没有执行就没有尝试）。
func (s RunState) MarkSkipped(v *Version, step StepID) (RunState, error) {
	if err := s.Validate(v); err != nil {
		return RunState{}, err
	}
	if _, ok := v.Step(step); !ok {
		return RunState{}, errors.Wrapf(ErrUnknownStep, "步骤 %s 不在版本内", step)
	}
	if s.IsSkipped(step) {
		return s.Clone(), nil // 幂等：重复记跳过不产生第二份记录
	}
	if s.IsDone(step) {
		return RunState{}, errors.Wrapf(ErrStepDone,
			"步骤 %s 已正常完成，不能改记为跳过", step)
	}
	out := s.Clone()
	out.Done = append(out.Done, step)
	out.Skipped = append(out.Skipped, step)
	return out, nil
}

// Reopen 显式重开步骤：把它们移出完成集（尝试记录保留 ⇒ 下一次尝试必须换代）。
//
// 这是宿主对「已终结/已完成」运行的表态；级联由 checkpoint.BuildPlanWithOptions
// 的依赖闭包给出，本方法只改完成集。
func (s RunState) Reopen(v *Version, steps ...StepID) (RunState, error) {
	if err := s.Validate(v); err != nil {
		return RunState{}, err
	}
	remove := make(map[StepID]bool, len(steps))
	for _, id := range steps {
		if _, ok := v.Step(id); !ok {
			return RunState{}, errors.Wrapf(ErrUnknownStep, "重开步骤 %s 不在版本内", id)
		}
		remove[id] = true
	}
	out := s.Clone()
	kept := out.Done[:0]
	for _, id := range out.Done {
		if !remove[id] {
			kept = append(kept, id)
		}
	}
	out.Done = kept
	keptSkip := out.Skipped[:0]
	for _, id := range out.Skipped {
		if !remove[id] {
			keptSkip = append(keptSkip, id)
		}
	}
	out.Skipped = keptSkip
	return out, nil
}

// IsSkipped 步骤是否被确定性跳过。
func (s RunState) IsSkipped(step StepID) bool {
	for _, id := range s.Skipped {
		if id == step {
			return true
		}
	}
	return false
}

// IsDone 步骤是否在完成集内。
func (s RunState) IsDone(step StepID) bool {
	for _, id := range s.Done {
		if id == step {
			return true
		}
	}
	return false
}
