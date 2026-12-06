package sop

import (
	"reflect"
	"strings"
	"testing"
)

func TestNodeKindVocab(t *testing.T) {
	all := AllNodeKinds()
	if len(all) != 5 {
		t.Fatalf("节点类别应为 5 类，实际 %d", len(all))
	}
	seen := map[NodeKind]bool{}
	for _, kind := range all {
		if !kind.Valid() {
			t.Fatalf("枚举里的 %q 未通过 Valid", kind)
		}
		if seen[kind] {
			t.Fatalf("枚举重复: %s", kind)
		}
		seen[kind] = true
	}
	for _, raw := range []NodeKind{"", "sop", "agentx", "Agent"} {
		if raw.Valid() {
			t.Fatalf("词表外的 %q 被判合法", raw)
		}
	}
}

func TestFailurePolicyVocab(t *testing.T) {
	for _, p := range AllFailurePolicies() {
		if !p.Valid() {
			t.Fatalf("枚举里的 %q 未通过 Valid", p)
		}
	}
	if FailurePolicy("").Valid() {
		t.Fatalf("空策略不应在词表内（零值语义走 Effective）")
	}
	if got := FailurePolicy("").Effective(); got != FailAbort {
		t.Fatalf("零值策略应生效为 abort，实际 %s", got)
	}
	if got := FailSkip.Effective(); got != FailSkip {
		t.Fatalf("非零策略不应被改写: %s", got)
	}
}

func TestVersionRefValidate(t *testing.T) {
	if err := (VersionRef{}).Validate(); err == nil {
		t.Fatalf("空引用应报错")
	}
	if err := (VersionRef{Definition: "d"}).Validate(); err == nil {
		t.Fatalf("缺版本应报错")
	}
	if err := (VersionRef{Definition: "d", Version: "v"}).Validate(); err != nil {
		t.Fatalf("合法引用报错: %v", err)
	}
}

func baseStep(id StepID, kind NodeKind) Step {
	return Step{ID: id, Kind: kind}
}

func TestVersionValidationFailsFast(t *testing.T) {
	cases := []struct {
		name  string
		def   DefinitionID
		ver   VersionID
		steps []Step
		want  string
	}{
		{name: "缺定义", ver: "v1", steps: []Step{baseStep("a", KindScript)}, want: "DefinitionID"},
		{name: "缺版本", def: "d", steps: []Step{baseStep("a", KindScript)}, want: "VersionID"},
		{name: "空版本", def: "d", ver: "v1", want: "没有任何步骤"},
		{name: "空步骤 ID", def: "d", ver: "v1", steps: []Step{baseStep("", KindScript)}, want: "ID 不能为空"},
		{name: "未知类别", def: "d", ver: "v1", steps: []Step{baseStep("a", "unknown")}, want: "类别不在词表内"},
		{name: "Isolated 与依赖并存", def: "d", ver: "v1", steps: []Step{
			baseStep("a", KindScript),
			{ID: "b", Kind: KindScript, Isolated: true, DependsOn: []StepID{"a"}},
		}, want: "同时声明了 Isolated"},
		{name: "未知失败策略", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, FailurePolicy: "panic"},
		}, want: "失败策略不在词表内"},
		{name: "负尝试次数", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, MaxAttempts: -1},
		}, want: "尝试次数不能为负"},
		{name: "retry 只有一次", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, FailurePolicy: FailRetry, MaxAttempts: 1},
		}, want: "没有第二次尝试"},
		{name: "When 内嵌换行表达式", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, When: "x > 1\n&& y"},
		}, want: "引用而不是 DSL"},
		{name: "子流程缺引用", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindSubWorkflow},
		}, want: "缺少 Sub 引用"},
		{name: "非子流程带引用", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, Sub: &VersionRef{Definition: "d", Version: "v"}},
		}, want: "却带了 Sub 引用"},
		{name: "空输入名", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, Inputs: []InputRef{{Name: "", From: OutputRef{Step: "b", Name: "x"}}}},
			baseStep("b", KindScript),
		}, want: "空的输入名"},
		{name: "输入名重复", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, Inputs: []InputRef{
				{Name: "x", From: OutputRef{Step: "b", Name: "v"}},
				{Name: "x", From: OutputRef{Step: "b", Name: "w"}},
			}},
			baseStep("b", KindScript),
		}, want: "输入名重复"},
		{name: "输入引用自己", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, Inputs: []InputRef{
				{Name: "x", From: OutputRef{Step: "a", Name: "v"}},
			}},
		}, want: "引用了自己的输出"},
		{name: "空输出名", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, Outputs: []string{""}},
		}, want: "空的输出名"},
		{name: "输出名重复", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, Outputs: []string{"x", "x"}},
		}, want: "输出名重复"},
		{name: "未知依赖", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, DependsOn: []StepID{"missing"}},
		}, want: "依赖/引用不存在"},
		{name: "自依赖", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, DependsOn: []StepID{"a"}},
		}, want: "依赖了自己"},
		{name: "依赖环", def: "d", ver: "v1", steps: []Step{
			{ID: "a", Kind: KindScript, DependsOn: []StepID{"b"}},
			{ID: "b", Kind: KindScript, DependsOn: []StepID{"a"}},
		}, want: "依赖图存在环"},
		{name: "步骤 ID 重复", def: "d", ver: "v1", steps: []Step{
			baseStep("a", KindScript), baseStep("a", KindAgent),
		}, want: "步骤 ID 重复"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewVersion(tc.def, tc.ver, tc.steps)
			if err == nil {
				t.Fatalf("期望报错，实际通过")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("错误文本不含 %q: %v", tc.want, err)
			}
		})
	}
}

func TestVersionNormalizesAndIsImmutable(t *testing.T) {
	stepsA := []Step{
		{ID: "b", Kind: KindScript, DependsOn: []StepID{"a", "a"}},
		{ID: "a", Kind: KindScript, Outputs: []string{"z", "a"}},
	}
	v1, err := NewVersion("def", "v1", stepsA)
	if err != nil {
		t.Fatal(err)
	}
	// 输入顺序不同、依赖/输出乱序重复：规范化后摘要必须相同。
	stepsB := []Step{
		{ID: "a", Kind: KindScript, Outputs: []string{"a", "z"}},
		{ID: "b", Kind: KindScript, DependsOn: []StepID{"a"}},
	}
	v2, err := NewVersion("def", "v1", stepsB)
	if err != nil {
		t.Fatal(err)
	}
	if v1.Digest() != v2.Digest() {
		t.Fatalf("同一内容不同书写顺序摘要不一致:\n%s\n%s", v1.Digest(), v2.Digest())
	}
	got := v1.Steps()
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("步骤没有按 ID 规范排序: %+v", got)
	}
	if !reflect.DeepEqual(got[0].Outputs, []string{"a", "z"}) {
		t.Fatalf("输出没有排序: %v", got[0].Outputs)
	}
	if !reflect.DeepEqual(got[1].DependsOn, []StepID{"a"}) {
		t.Fatalf("依赖没有排序去重: %v", got[1].DependsOn)
	}
	// 改写返回值不得穿透版本。
	got[0].Outputs[0] = "hacked"
	got[0].ID = "hacked"
	again, _ := v1.Step("a")
	if again.ID != "a" || !reflect.DeepEqual(again.Outputs, []string{"a", "z"}) {
		t.Fatalf("版本被返回值改写: %+v", again)
	}
	if v1.Ref().Digest != v1.Digest() || v1.Ref().Version != "v1" {
		t.Fatalf("Ref 与版本不一致: %+v", v1.Ref())
	}
}

func TestVersionDigestChangesWithContent(t *testing.T) {
	a, err := NewVersion("def", "v1", []Step{{ID: "a", Kind: KindScript}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewVersion("def", "v2", []Step{{ID: "a", Kind: KindScript}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewVersion("def", "v1", []Step{{ID: "a", Kind: KindAgent}})
	if err != nil {
		t.Fatal(err)
	}
	if a.Digest() == b.Digest() || a.Digest() == c.Digest() || b.Digest() == c.Digest() {
		t.Fatalf("版本/内容变化摘要未变")
	}
	if _, ok := a.Step("missing"); ok {
		t.Fatalf("未知步骤不应命中")
	}
	if _, ok := a.Step("a"); !ok {
		t.Fatalf("已知步骤未命中")
	}
}

func TestStepEffectiveDeps(t *testing.T) {
	s := Step{
		ID:        "join",
		Kind:      KindScript,
		DependsOn: []StepID{"b", "a", "a"},
		Inputs: []InputRef{
			{Name: "x", From: OutputRef{Step: "c", Name: "v"}},
			{Name: "y", From: OutputRef{Step: "a", Name: "w"}},
		},
	}
	got := s.EffectiveDeps()
	if !reflect.DeepEqual(got, []StepID{"a", "b", "c"}) {
		t.Fatalf("有效依赖不是排序去重集: %v", got)
	}
	if err := s.Validate(); err != nil {
		t.Fatalf("合法步骤校验失败: %v", err)
	}
	// 直接调用 Validate 不要求排序（规范化在 NewVersion）。
	if err := (Step{ID: "x", Kind: KindScript, DependsOn: []StepID{"a", "a"}}).Validate(); err != nil {
		t.Fatalf("重复依赖不应在单步校验阶段报错: %v", err)
	}
	if err := (Step{ID: "x", Kind: KindScript}).Validate(); err != nil {
		t.Fatalf("合法单步不应报错: %v", err)
	}
}
