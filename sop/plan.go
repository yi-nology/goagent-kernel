package sop

import (
	"strings"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/checkpoint"
)

// 条件/计划相关的哨兵错误。
var (
	// ErrConditionUnresolved 执行前没有给出某个条件步骤的判定（不得默认选中）。
	ErrConditionUnresolved = errors.New("sop: 条件步骤没有给出判定")
	// ErrUnexpectedCondition 给一个没有 When 的步骤提供了条件判定（宿主解析错位）。
	ErrUnexpectedCondition = errors.New("sop: 步骤没有声明条件却提供了判定")
	// ErrConditionNotApplicable 判定键落在了**本次计划不执行**的步骤上
	// （issue #695）：版本内存在，但不在本次 Run 集合内（已跳过 / 已完成 /
	// 别的轮次留下的旧判定表）。
	//
	// 与 ErrUnknownStep 分开：那条是「版本外」（拼错了 ID），这条是
	// 「版本内但本次不执行」——两者的排障方向不同（查版本 vs 查判定表
	// 是上一轮/别的计划留下的）。
	ErrConditionNotApplicable = errors.New("sop: 判定键不在本次执行集内")
	// ErrPlanBlocked 计划被 kernel 判为阻断（不可继续执行）。
	ErrPlanBlocked = errors.New("sop: 计划被阻断")
)

// PlanOptions 显式重开/重跑（与 checkpoint.BuildPlanOptions 同形）。
type PlanOptions struct {
	// Reopen 显式重开：按依赖闭包级联。
	Reopen []StepID
	// ForceRun 显式重跑：只改判目标，不级联。
	ForceRun []StepID
}

// Plan 下一步执行计划（确定性：同版本 + 同状态 ⇒ 逐字相同的 JSON）。
type Plan struct {
	Version  VersionRef `json:"version"`
	Run      []StepID   `json:"run"`
	Skip     []StepID   `json:"skip"`
	Reopened []StepID   `json:"reopened"`
	Waves    [][]StepID `json:"waves"`
	Blocked  bool       `json:"blocked"`
	// Anomalies kernel 报告的不一致（不裁决）。
	Anomalies []checkpoint.Anomaly `json:"anomalies"`
}

// BuildPlan 由版本与运行状态算下一步计划。
//
// 依赖闭包、终态闸、重开/重跑级联全部交给
// checkpoint.BuildPlanWithOptions——本包不写第二套依赖判据。本包只做
// 三件事：版本绑定校验、规范化投影、按依赖分波（执行调度视图）。
func BuildPlan(v *Version, state RunState, opts PlanOptions) (Plan, error) {
	if v == nil {
		return Plan{}, errors.New("sop: 算计划缺版本（nil Version）")
	}
	if err := state.Validate(v); err != nil {
		return Plan{}, err
	}
	defs := make([]checkpoint.StepDef, 0, v.Len())
	for _, s := range v.steps {
		deps := s.EffectiveDeps()
		depIDs := make([]string, len(deps))
		for i, id := range deps {
			depIDs[i] = string(id)
		}
		defs = append(defs, checkpoint.StepDef{
			ID:        string(s.ID),
			Label:     s.Label,
			DependsOn: depIDs,
			Isolated:  len(deps) == 0,
		})
	}
	cpOpts := checkpoint.BuildPlanOptions{
		Reopen:   idsToStrings(opts.Reopen),
		ForceRun: idsToStrings(opts.ForceRun),
	}
	inner := checkpoint.BuildPlanWithOptions(defs, &checkpoint.Snapshot{
		RunID:  state.RunID,
		Status: state.Status,
		Done:   idsToStrings(state.Done),
	}, cpOpts)
	p := Plan{
		Version:   v.Ref(),
		Run:       stringsToIDs(inner.Run),
		Skip:      stringsToIDs(inner.Skip),
		Reopened:  stringsToIDs(inner.Reopened),
		Blocked:   inner.Blocked(),
		Anomalies: append([]checkpoint.Anomaly(nil), inner.Anomalies...),
	}
	p.Waves = waves(v, p.Run)
	normalizePlan(&p)
	return p, nil
}

// ApplyConditions 把宿主解析出的条件判定落到计划上。
//
// 契约（确定性）：
//   - 条件为 false ⇒ 该步骤**跳过**（计完成，与 checkpoint 的 Done 口径一致）；
//   - 没有任何依赖（或仍有非跳过依赖）的步骤照常执行；
//   - 上游**全部**跳过的步骤自动跳过（分支未选中的传递）；
//   - 条件步骤缺少判定 ⇒ ErrConditionUnresolved（不得默认选中）；
//   - 给没有 When 的步骤提供判定 ⇒ ErrUnexpectedCondition。
//
// 返回的新计划里 Run/Skip/Waves 已按上述规则重算；调用方按 Skip 把对应
// 步骤写入运行状态（RunState.MarkSkipped）。
func ApplyConditions(v *Version, state RunState, p Plan, decisions map[StepID]bool) (Plan, error) {
	if v == nil {
		return Plan{}, errors.New("sop: 应用条件缺版本（nil Version）")
	}
	if err := state.Validate(v); err != nil {
		return Plan{}, err
	}
	if err := p.Version.Validate(); err != nil {
		return Plan{}, err
	}
	if p.Version.Definition != v.Definition() || p.Version.Version != v.ID() {
		return Plan{}, errors.Wrapf(ErrVersionMismatch,
			"计划来自 %s@%s，当前版本 %s@%s",
			p.Version.Definition, p.Version.Version, v.Definition(), v.ID())
	}
	if p.Blocked {
		return Plan{}, errors.Wrap(ErrPlanBlocked, "被阻断的计划不应用条件")
	}
	skip := make(map[StepID]bool, len(p.Skip))
	for _, id := range p.Skip {
		skip[id] = true
	}
	// autoSkip 只收「跳过」语义的前驱（历史跳过 + 本次条件未选中），
	// 不含「已完成」——已成功的前驱不使下游跳过。
	autoSkip := make(map[StepID]bool, len(state.Skipped)+len(p.Run))
	for _, id := range state.Skipped {
		if _, ok := v.Step(id); ok {
			autoSkip[id] = true
		}
	}
	// 判定键的归属判定（issue #695）：入口先对 decisions 的**键全集**做归属
	// 判定。此前只读 p.Run 里的键 ⇒ 落在 Run 之外的判定（指向已跳过步骤、
	// 或版本外拼错的 ID）被**静默丢弃**；而同函数对「Run 内没有 When 却给了
	// 判定」是显式报错的——契约口径是「判定错位必须显形」，两处口径必须一致。
	//
	// 两种错位分两条哨兵：版本外 → ErrUnknownStep（对齐既有口径）；版本内
	// 但本次不执行 → ErrConditionNotApplicable。
	inRun := make(map[StepID]bool, len(p.Run))
	for _, id := range p.Run {
		inRun[id] = true
	}
	for id := range decisions {
		if _, ok := v.Step(id); !ok {
			return Plan{}, errors.Wrapf(ErrUnknownStep, "判定键 %s 不在版本内", id)
		}
		if !inRun[id] {
			return Plan{}, errors.Wrapf(ErrConditionNotApplicable,
				"判定键 %s 不在本次执行集内（本次执行集：%v）", id, p.Run)
		}
	}
	for _, id := range p.Run {
		s, ok := v.Step(id)
		if !ok {
			return Plan{}, errors.Wrapf(ErrUnknownStep, "计划里的步骤 %s 不在版本内", id)
		}
		taken, decided := decisions[id]
		if strings.TrimSpace(s.When) == "" {
			if decided {
				return Plan{}, errors.Wrapf(ErrUnexpectedCondition, "步骤 %s 没有声明 When", id)
			}
			continue
		}
		if !decided {
			return Plan{}, errors.Wrapf(ErrConditionUnresolved, "步骤 %s 的 When=%q 没有判定", id, s.When)
		}
		if !taken {
			skip[id] = true
			autoSkip[id] = true
		}
	}
	// 上游全跳过 ⇒ 自动跳过（固定点迭代；图无环，必然收敛）。
	for changed := true; changed; {
		changed = false
		for _, id := range p.Run {
			if skip[id] {
				continue
			}
			s, _ := v.Step(id)
			deps := s.EffectiveDeps()
			if len(deps) == 0 {
				continue
			}
			allSkipped := true
			for _, dep := range deps {
				if !autoSkip[dep] {
					allSkipped = false
					break
				}
			}
			if allSkipped {
				skip[id] = true
				autoSkip[id] = true
				changed = true
			}
		}
	}
	out := Plan{
		Version:   p.Version,
		Reopened:  append([]StepID(nil), p.Reopened...),
		Blocked:   p.Blocked,
		Anomalies: append([]checkpoint.Anomaly(nil), p.Anomalies...),
	}
	for _, s := range v.steps {
		if skip[s.ID] {
			out.Skip = append(out.Skip, s.ID)
		}
	}
	for _, id := range p.Run {
		if !skip[id] {
			out.Run = append(out.Run, id)
		}
	}
	out.Waves = waves(v, out.Run)
	normalizePlan(&out)
	return out, nil
}

// waves 把待执行步骤按依赖分波（同波互不依赖；波内保持 Run 顺序）。
func waves(v *Version, ids []StepID) [][]StepID {
	if len(ids) == 0 {
		return [][]StepID{}
	}
	inRun := make(map[StepID]bool, len(ids))
	for _, id := range ids {
		inRun[id] = true
	}
	memo := make(map[StepID]int, len(ids))
	var waveOf func(StepID) int
	waveOf = func(id StepID) int {
		if w, ok := memo[id]; ok {
			return w
		}
		w := 0
		if s, ok := v.Step(id); ok {
			for _, dep := range s.EffectiveDeps() {
				if !inRun[dep] {
					continue
				}
				if dw := waveOf(dep) + 1; dw > w {
					w = dw
				}
			}
		}
		memo[id] = w
		return w
	}
	maxWave := -1
	for _, id := range ids {
		if w := waveOf(id); w > maxWave {
			maxWave = w
		}
	}
	out := make([][]StepID, maxWave+1)
	for _, id := range ids {
		w := waveOf(id)
		out[w] = append(out[w], id)
	}
	return out
}

func normalizePlan(p *Plan) {
	if p.Run == nil {
		p.Run = []StepID{}
	}
	if p.Skip == nil {
		p.Skip = []StepID{}
	}
	if p.Reopened == nil {
		p.Reopened = []StepID{}
	}
	if p.Waves == nil {
		p.Waves = [][]StepID{}
	}
	if p.Anomalies == nil {
		p.Anomalies = []checkpoint.Anomaly{}
	}
}

func idsToStrings(ids []StepID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}

func stringsToIDs(ids []string) []StepID {
	out := make([]StepID, len(ids))
	for i, id := range ids {
		out[i] = StepID(id)
	}
	return out
}
