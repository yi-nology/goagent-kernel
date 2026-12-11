package sop

import (
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/contract"
)

// #695：ApplyConditions 对 decisions 键全集做归属判定——
// ① 版本外 ID（拼错的 StepID）⇒ ErrUnknownStep（此前被**静默丢弃**：条件步骤
//
//	若恰好也漏判，会以 ErrConditionUnresolved 报「没给判定」，错误归因指向
//	「没给」，实际是「给了但给错键」）；
//
// ② 版本内但不在 p.Run（如已被跳过的步骤）⇒ 幂等忽略（该步骤本次不运行，
//
//	判定没有效果；报错会打断「判定表覆盖全版本」的宿主用法）；
//
// ③ Run 内 ⇒ 既有行为逐字不变。
func TestApplyConditionsDecisionKeyOwnership(t *testing.T) {
	v := conditionVersion(t)
	st, _ := NewRunState(v, "cond-owner")
	st.Status = contract.StatusRunning
	st.Done = []StepID{"root"}
	base, err := BuildPlan(v, st, PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// ③ Run 内：既有行为逐字不变。
	p, err := ApplyConditions(v, st, base, map[StepID]bool{"branch_a": false, "branch_b": true})
	if err != nil {
		t.Fatalf("Run 内判定不应报错: %v", err)
	}
	if len(p.Run) == 0 || len(p.Skip) == 0 {
		t.Fatalf("Run 内判定后的计划不对: run=%v skip=%v", p.Run, p.Skip)
	}

	// ② 版本内但不在 p.Run：幂等忽略，不报错。
	//    复用上一次应用后的计划——branch_a 已在 Skip 里。
	if _, err := ApplyConditions(v, st, p, map[StepID]bool{"branch_b": true, "branch_a": true}); err != nil {
		t.Fatalf("Skip 内判定应幂等忽略: %v", err)
	}

	// ① 版本外：显形报错。
	if _, err := ApplyConditions(v, st, base, map[StepID]bool{
		"branch_b": true, "typo_step": true,
	}); !errors.Is(err, ErrUnknownStep) {
		t.Fatalf("版本外判定键应报 ErrUnknownStep（不得静默丢弃）: %v", err)
	}
}
