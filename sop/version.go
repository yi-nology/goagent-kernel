package sop

// 版本的规范化、图校验与摘要。拆分自 types.go（结构阈值 max_file_lines=400）。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	"github.com/oekit/pkg/errors"
)

// normalizeStep 深拷贝并规范化可变容器（排序去重）。
func normalizeStep(s Step) Step {
	out := cloneStep(s)
	out.DependsOn = sortedUniqueIDs(out.DependsOn)
	out.Outputs = sortedStrings(out.Outputs)
	sort.Slice(out.Inputs, func(i, j int) bool { return out.Inputs[i].Name < out.Inputs[j].Name })
	return out
}

// cloneStep 深拷贝一个步骤。
func cloneStep(s Step) Step {
	out := s
	out.DependsOn = append([]StepID(nil), s.DependsOn...)
	out.Outputs = append([]string(nil), s.Outputs...)
	out.Inputs = append([]InputRef(nil), s.Inputs...)
	if s.Sub != nil {
		sub := *s.Sub
		out.Sub = &sub
	}
	return out
}

func sortedUniqueIDs(ids []StepID) []StepID {
	set := make(map[StepID]bool, len(ids))
	out := make([]StepID, 0, len(ids))
	for _, id := range ids {
		if id == "" || set[id] {
			continue
		}
		set[id] = true
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// sortedStrings 只排序不去重：输出的重复/空名是声明缺陷，留给 Validate 报出，
// 不静默吞掉（依赖的重复则无害，走 sortedUniqueIDs）。
func sortedStrings(vals []string) []string {
	out := append([]string(nil), vals...)
	sort.Strings(out)
	return out
}

// validateGraph 校验依赖/引用存在且无环。
func validateGraph(steps []Step, index map[StepID]int) error {
	for _, s := range steps {
		for _, dep := range s.EffectiveDeps() {
			if _, ok := index[dep]; !ok {
				return errors.Newf("sop: 步骤 %s 的依赖/引用不存在: %s", s.ID, dep)
			}
			if dep == s.ID {
				return errors.Newf("sop: 步骤 %s 依赖了自己", s.ID)
			}
		}
	}
	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := make(map[StepID]int, len(steps))
	var visit func(id StepID, path []StepID) error
	visit = func(id StepID, path []StepID) error {
		switch color[id] {
		case gray:
			return errors.Newf("sop: 依赖图存在环: %v → %s", path, id)
		case black:
			return nil
		}
		color[id] = gray
		i := index[id]
		for _, dep := range steps[i].EffectiveDeps() {
			if err := visit(dep, append(path, id)); err != nil {
				return err
			}
		}
		color[id] = black
		return nil
	}
	for _, s := range steps {
		if err := visit(s.ID, nil); err != nil {
			return err
		}
	}
	return nil
}

// computeDigest 版本内容的稳定摘要（步骤/依赖/输入/输出均已规范排序）。
func computeDigest(def DefinitionID, ver VersionID, steps []Step) (string, error) {
	raw, err := json.Marshal(struct {
		Definition DefinitionID `json:"definition"`
		Version    VersionID    `json:"version"`
		Steps      []Step       `json:"steps"`
	}{Definition: def, Version: ver, Steps: steps})
	if err != nil {
		return "", errors.Wrap(err, "sop: 版本摘要序列化失败")
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
