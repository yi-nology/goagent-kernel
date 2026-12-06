package controlplane

import (
	"context"
	"testing"
)

func cmdPause() Command {
	return Command{
		ID: "cmd-1", Type: ActionPause,
		Target:             CommandTarget{RunID: "run-1"},
		ExpectedGeneration: 3, Operator: "op", Basis: "需要改方案",
	}
}

func cmdRetry() Command {
	c := cmdPause()
	c.ID = "cmd-2"
	c.Type = ActionRetry
	c.Target.StepID = "step-1"
	return c
}

func TestCommandTypes(t *testing.T) {
	all := AllCommandTypes()
	if len(all) != 9 {
		t.Fatalf("指令应恰为 9 类，实得 %d：%v", len(all), all)
	}
	for _, c := range all {
		if !IsCommandType(c) {
			t.Errorf("%q 不在指令词表内", c)
		}
	}
	// 三类破坏性动作不是「执行干预指令」；查询更不是。
	for _, not := range []CommandType{ActionQuery, ActionForceRelease, ActionAdjudicate, ActionTerminate, "bogus"} {
		if IsCommandType(not) {
			t.Errorf("%q 被判成执行干预指令", not)
		}
	}
	all[0] = Action("__tampered__")
	if AllCommandTypes()[0] != ActionPause {
		t.Fatal("AllCommandTypes 返回了共享切片")
	}
}

func TestCommandValidate(t *testing.T) {
	if err := cmdPause().Validate(); err != nil {
		t.Fatalf("合法 Pause 被拒：%v", err)
	}
	if err := cmdRetry().Validate(); err != nil {
		t.Fatalf("合法 Retry 被拒：%v", err)
	}
	bad := []struct {
		name string
		cmd  Command
	}{
		{"缺 ID", func() Command { c := cmdPause(); c.ID = ""; return c }()},
		{"词表外指令", func() Command { c := cmdPause(); c.Type = ActionQuery; return c }()},
		{"缺 RunID", func() Command { c := cmdPause(); c.Target.RunID = "  "; return c }()},
		{"缺操作者", func() Command { c := cmdPause(); c.Operator = ""; return c }()},
		{"缺依据", func() Command { c := cmdPause(); c.Basis = ""; return c }()},
		{"缺期望代次", func() Command { c := cmdPause(); c.ExpectedGeneration = 0; return c }()},
		{"步骤级指令缺 StepID", func() Command { c := cmdPause(); c.Type = ActionRerunFrom; return c }()},
	}
	for _, b := range bad {
		t.Run(b.name, func(t *testing.T) {
			if err := b.cmd.Validate(); err == nil {
				t.Fatal("不自洽的指令被放行")
			}
		})
	}
}

func TestCommandSupport(t *testing.T) {
	var zero CommandSupport
	for _, c := range AllCommandTypes() {
		if zero.Supports(c) {
			t.Errorf("零值 CommandSupport 支持了 %q（必须 fail-closed）", c)
		}
	}
	full := FullCommandSupport()
	for _, c := range AllCommandTypes() {
		if !full.Supports(c) {
			t.Errorf("FullCommandSupport 漏了 %q", c)
		}
	}
	onlyPause := CommandSupport{Pause: true}
	if !onlyPause.Supports(ActionPause) || onlyPause.Supports(ActionResume) {
		t.Fatal("CommandSupport 的逐项声明不生效")
	}
}

func TestDecide(t *testing.T) {
	full := FullCommandSupport()
	state := TargetState{Generation: 3, AtSafePoint: true}
	cases := []struct {
		name  string
		state TargetState
		supp  CommandSupport
		cmd   Command
		want  DecisionOutcome
	}{
		{"接受", state, full, cmdPause(), DecisionAccepted},
		{"过期", TargetState{Generation: 4, AtSafePoint: true}, full, cmdPause(), DecisionRejectedStale},
		{"重复", TargetState{Generation: 3, Duplicate: true, AtSafePoint: true}, full, cmdPause(), DecisionRejectedDuplicate},
		{"终局拒绝 Pause", TargetState{Generation: 3, Terminal: true, AtSafePoint: true}, full, cmdPause(), DecisionRejectedTerminal},
		{"终局允许 Reopen", TargetState{Generation: 3, Terminal: true, AtSafePoint: true}, full,
			func() Command { c := cmdPause(); c.Type = ActionReopen; c.Target.StepID = "s1"; return c }(), DecisionAccepted},
		{"取消封口", TargetState{Generation: 3, Cancelled: true, AtSafePoint: true}, full, cmdPause(), DecisionRejectedCancelled},
		{"围栏失效", TargetState{Generation: 3, Fenced: true, AtSafePoint: true}, full, cmdPause(), DecisionRejectedFenced},
		{"能力不支持", state, CommandSupport{}, cmdPause(), DecisionRejectedUnsupported},
		{"安全点延后", TargetState{Generation: 3}, full, cmdPause(), DecisionDeferredAtSafePoint},
		// 次序：状态面先于幂等/并发/能力。
		{"围栏优先于重复", TargetState{Generation: 3, Fenced: true, Duplicate: true, AtSafePoint: true}, full, cmdPause(), DecisionRejectedFenced},
		{"取消优先于过期", TargetState{Generation: 9, Cancelled: true, AtSafePoint: true}, full, cmdPause(), DecisionRejectedCancelled},
		{"重复优先于过期", TargetState{Generation: 9, Duplicate: true, AtSafePoint: true}, full, cmdPause(), DecisionRejectedDuplicate},
		{"过期优先于能力", TargetState{Generation: 9, AtSafePoint: true}, CommandSupport{}, cmdPause(), DecisionRejectedStale},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Decide(c.state, c.supp, c.cmd)
			if err != nil {
				t.Fatalf("裁决失败：%v", err)
			}
			if got.Outcome != c.want {
				t.Fatalf("Outcome = %q，期望 %q（reason=%q）", got.Outcome, c.want, got.Reason)
			}
			if got.Reason == "" {
				t.Fatal("裁决结论没有原因（拒绝必须能进报告）")
			}
		})
	}
	if _, err := Decide(state, full, Command{}); err == nil {
		t.Fatal("非法指令被裁决成功（应先报校验错误）")
	}
	if d, _ := Decide(TargetState{Generation: 3}, full, cmdPause()); !d.Accepted() {
		t.Fatal("deferred_at_safe_point 是「已接受、延后执行」")
	}
}

func TestCommandAuditEntry(t *testing.T) {
	c := cmdRetry()
	e, err := c.AuditEntry()
	if err != nil {
		t.Fatalf("留痕投影失败：%v", err)
	}
	if e.Action != ActionRetry || e.Target != "run-1/step-1" || e.Operator != "op" || e.Basis == "" {
		t.Fatalf("留痕字段不对：%+v", e)
	}
	var aud MemAuditor
	if err := aud.Append(context.Background(), e); err != nil {
		t.Fatalf("指令投影的留痕被拒：%v", err)
	}
	if _, err := (Command{}).AuditEntry(); err == nil {
		t.Fatal("非法指令投影留痕成功")
	}
}

func TestDecisionOutcomes(t *testing.T) {
	all := AllDecisionOutcomes()
	if len(all) != 8 {
		t.Fatalf("裁决结果应恰为 8 个，实得 %v", all)
	}
	for _, o := range all {
		if !o.Valid() {
			t.Errorf("%q 不 Valid", o)
		}
	}
	for _, o := range []DecisionOutcome{"", "ok", "rejected_everything"} {
		if o.Valid() {
			t.Errorf("词表外取值 %q 被判合法", o)
		}
	}
}
