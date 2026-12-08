package sop

import (
	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/artifact"
)

// StepRecord 一个步骤完成时**实际使用的产物引用**（K-03 失效传播的判据）。
//
// Inputs 按上游步骤 ID 记录；Output 记录本步骤产出的引用（可为 nil——控制类
// 节点可能不产出产物）。没有记录 = 宿主没有声明输入版本，Invalidate 默认
// fail-closed（无法判定 ⇒ 进 Run 集）。
type StepRecord struct {
	// Inputs 上游步骤 → 本次实际消费的产物引用。
	Inputs map[StepID]artifact.Ref `json:"inputs,omitempty"`
	// Output 本步骤产出的产物引用（nil = 不产出/不登记）。
	Output *artifact.Ref `json:"output,omitempty"`
}

// clone 深拷贝（map 与指针）。
func (r StepRecord) clone() StepRecord {
	out := r
	if r.Inputs != nil {
		out.Inputs = make(map[StepID]artifact.Ref, len(r.Inputs))
		for k, v := range r.Inputs {
			out.Inputs[k] = v
		}
	}
	if r.Output != nil {
		ref := *r.Output
		out.Output = &ref
	}
	return out
}

// Validate 判记录是否自洽（步骤存在、引用合法、输入步骤存在且不是自己）。
func (r StepRecord) Validate(v *Version, step StepID) error {
	if v == nil {
		return errors.New("sop: 产物记录校验缺版本（nil Version）")
	}
	if _, ok := v.Step(step); !ok {
		return errors.Wrapf(ErrUnknownStep, "产物记录步骤 %s 不在版本内", step)
	}
	for dep, ref := range r.Inputs {
		if dep == step {
			return errors.Newf("sop: 步骤 %s 的产物记录把自身列为输入", step)
		}
		if _, ok := v.Step(dep); !ok {
			return errors.Newf("sop: 步骤 %s 的产物记录含版本外输入: %s", step, dep)
		}
		if err := ref.Validate(); err != nil {
			return errors.Wrap(err, "sop: 产物记录输入", "step", string(step), "input", string(dep))
		}
	}
	if r.Output != nil {
		if err := r.Output.Validate(); err != nil {
			return errors.Wrap(err, "sop: 产物记录输出", "step", string(step))
		}
	}
	return nil
}

// CompleteStepWithResult 收口一次尝试**并记录产物引用**（K-03 的落点）。
//
// 与 CompleteStep 的区别只在「多记一份实际消费/产出的引用」；尝试归属判据
// 完全一致（AcceptResult）。没有未跳过有效前驱的步骤可以传空 StepRecord——它表示
// 「已判定：本步骤无产物依赖」，与「没有记录」是两回事（后者 fail-closed）；
// 存在未跳过前驱时，rec.Inputs 必须覆盖全部未跳过 EffectiveDeps（issue #612：
// 拒绝部分记录，防止未记录的前驱被静默当成已判定无依赖）。
func (s RunState) CompleteStepWithResult(v *Version, step StepID, attempt AttemptID, rec StepRecord) (RunState, error) {
	if err := rec.Validate(v, step); err != nil {
		return RunState{}, err
	}
	st, ok := v.Step(step)
	if !ok {
		return RunState{}, errors.Wrapf(ErrUnknownStep, "步骤 %s 不在版本内", step)
	}
	for _, dep := range st.EffectiveDeps() {
		if s.IsSkipped(dep) {
			continue // 确定性跳过的前驱未执行、无产物引用
		}
		if _, exists := rec.Inputs[dep]; !exists {
			return RunState{}, errors.Newf("sop: 步骤 %s 的产物记录缺少前驱 %s 的输入引用（未跳过的前驱必须全部登记）", step, dep)
		}
	}
	out, err := s.CompleteStep(v, step, attempt)
	if err != nil {
		return RunState{}, err
	}
	if out.Records == nil {
		out.Records = map[StepID]StepRecord{}
	}
	out.Records[step] = rec.clone()
	return out, nil
}
