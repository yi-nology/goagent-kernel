package runner

import (
	"github.com/oekit/pkg/errors"
	"strings"
	"testing"

	"github.com/yi-nology/goagent-kernel/artifact"
	"github.com/yi-nology/goagent-kernel/backend"
	"github.com/yi-nology/goagent-kernel/controlplane"
	"github.com/yi-nology/goagent-kernel/delegate"
)

func baseDescriptor() Descriptor {
	return Descriptor{
		ID:           "exec-a",
		Capabilities: []delegate.Capability{"shell", "browser"},
		Isolation:    backend.IsolationContainer,
		Regions:      []string{"cn-north", "cn-south"},
		Workspaces:   []artifact.WorkspaceRef{{ID: "ws-1", Scope: "run", Owner: "tenant-a"}},
		Commands:     controlplane.FullCommandSupport(),
		Capacity:     Resources{CPU: 8, MemoryBytes: 16 << 30, Slots: 4},
	}
}

func baseRequirements() Requirements {
	return Requirements{
		Capabilities: []delegate.Capability{"shell"},
		MinIsolation: backend.IsolationProcess,
		Region:       "cn-north",
		Workspaces:   []artifact.WorkspaceRef{{ID: "ws-1", Scope: "run", Owner: "tenant-a"}},
		Commands:     []controlplane.CommandType{controlplane.ActionPause, controlplane.ActionResume},
		Resources:    Resources{CPU: 2, MemoryBytes: 1 << 30, Slots: 1},
	}
}

func mustMatch(t *testing.T, desc Descriptor, req Requirements, available Resources) Verdict {
	t.Helper()
	v, err := Match(desc, req, available)
	if err != nil {
		t.Fatalf("Match 失败：%v", err)
	}
	return v
}

func TestMatchAcceptsSatisfiedDescriptor(t *testing.T) {
	v := mustMatch(t, baseDescriptor(), baseRequirements(), baseDescriptor().Capacity)
	if !v.OK || len(v.Mismatches) != 0 {
		t.Fatalf("应匹配：%+v", v)
	}
}

func TestMatchRejectsMissingCapability(t *testing.T) {
	req := baseRequirements()
	req.Capabilities = []delegate.Capability{"shell", "gpu"}
	v := mustMatch(t, baseDescriptor(), req, baseDescriptor().Capacity)
	assertMismatch(t, v, MismatchMissingCapability, "gpu")
}

func TestMatchRejectsUnsupportedCommand(t *testing.T) {
	desc := baseDescriptor()
	desc.Commands = controlplane.CommandSupport{Pause: true}
	req := baseRequirements()
	req.Commands = []controlplane.CommandType{controlplane.ActionPause, controlplane.ActionSteer}
	v := mustMatch(t, desc, req, desc.Capacity)
	assertMismatch(t, v, MismatchMissingCapability, "steer")
}

func TestMatchRejectsInsufficientIsolation(t *testing.T) {
	req := baseRequirements()
	req.MinIsolation = backend.IsolationVM
	v := mustMatch(t, baseDescriptor(), req, baseDescriptor().Capacity)
	assertMismatch(t, v, MismatchIsolationInsufficient, "vm")
}

func TestMatchRejectsInsufficientCapacity(t *testing.T) {
	req := baseRequirements()
	req.Resources.CPU = 9
	v := mustMatch(t, baseDescriptor(), req, baseDescriptor().Capacity)
	assertMismatch(t, v, MismatchQuotaInsufficient, "容量")
}

func TestMatchRejectsInsufficientAvailableQuota(t *testing.T) {
	req := baseRequirements()
	v := mustMatch(t, baseDescriptor(), req, Resources{CPU: 1, MemoryBytes: 1 << 30, Slots: 1})
	assertMismatch(t, v, MismatchQuotaInsufficient, "可用")
}

func TestMatchRejectsRegionAndWorkspaceAffinity(t *testing.T) {
	req := baseRequirements()
	req.Region = "eu-west"
	req.Workspaces = append(req.Workspaces, artifact.WorkspaceRef{ID: "ws-2"})
	v := mustMatch(t, baseDescriptor(), req, baseDescriptor().Capacity)
	if v.OK {
		t.Fatal("亲和冲突应拒绝")
	}
	regions, workspaces := 0, 0
	for _, m := range v.Mismatches {
		if m.Kind != MismatchAffinityConflict {
			continue
		}
		if strings.Contains(m.Detail, "eu-west") {
			regions++
		}
		if strings.Contains(m.Detail, "ws-2") {
			workspaces++
		}
	}
	if regions != 1 || workspaces != 1 {
		t.Fatalf("亲和原因不完整：%+v", v.Mismatches)
	}
}

func TestMatchReasonsAreDeterministic(t *testing.T) {
	req := baseRequirements()
	req.Capabilities = []delegate.Capability{"gpu"}
	req.MinIsolation = backend.IsolationVM
	req.Region = "eu-west"
	desc := baseDescriptor()
	first := mustMatch(t, desc, req, Resources{})
	second := mustMatch(t, desc, req, Resources{})
	if len(first.Mismatches) != len(second.Mismatches) {
		t.Fatalf("两次匹配原因数量不同：%d vs %d", len(first.Mismatches), len(second.Mismatches))
	}
	for i := range first.Mismatches {
		if first.Mismatches[i] != second.Mismatches[i] {
			t.Fatalf("原因顺序不稳定：%+v vs %+v", first.Mismatches, second.Mismatches)
		}
	}
}

func TestMatchRejectsInvalidInputs(t *testing.T) {
	if _, err := Match(Descriptor{}, baseRequirements(), Resources{}); err == nil {
		t.Fatal("空执行体声明应报错")
	}
	desc := baseDescriptor()
	req := baseRequirements()
	req.MinIsolation = backend.Isolation(99)
	if _, err := Match(desc, req, desc.Capacity); err == nil {
		t.Fatal("越界隔离下限应报错")
	}
	req = baseRequirements()
	req.Commands = []controlplane.CommandType{"not-a-command"}
	if _, err := Match(desc, req, desc.Capacity); err == nil {
		t.Fatal("词表外指令应报错")
	}
	req = baseRequirements()
	req.Resources.CPU = -1
	if _, err := Match(desc, req, desc.Capacity); err == nil {
		t.Fatal("负资源需求应报错")
	}
	if _, err := Match(desc, baseRequirements(), Resources{Slots: -1}); err == nil {
		t.Fatal("负可用量应报错")
	}
}

func TestDescriptorRejectsDuplicateDeclarations(t *testing.T) {
	desc := baseDescriptor()
	desc.Capabilities = append(desc.Capabilities, "shell")
	if err := desc.Validate(); err == nil {
		t.Fatal("重复能力应报错")
	}
	desc = baseDescriptor()
	desc.Regions = append(desc.Regions, "cn-north")
	if err := desc.Validate(); err == nil {
		t.Fatal("重复区域应报错")
	}
	desc = baseDescriptor()
	desc.Workspaces = append(desc.Workspaces, desc.Workspaces[0])
	if err := desc.Validate(); err == nil {
		t.Fatal("重复工作区应报错")
	}
	desc = baseDescriptor()
	desc.Capabilities = append(desc.Capabilities, " ")
	if err := desc.Validate(); err == nil {
		t.Fatal("空能力应报错")
	}
}

func TestSelectPrefersLeastSufficientIsolation(t *testing.T) {
	weak := baseDescriptor()
	weak.ID = "weak"
	weak.Isolation = backend.IsolationProcess
	strong := baseDescriptor()
	strong.ID = "strong"
	strong.Isolation = backend.IsolationVM
	req := baseRequirements()
	req.MinIsolation = backend.IsolationProcess

	got, err := Select(req, []Descriptor{strong, weak}, func(d Descriptor) Resources { return d.Capacity })
	if err != nil {
		t.Fatalf("Select 失败：%v", err)
	}
	if got.ID != "weak" {
		t.Fatalf("应选最弱够用隔离，实际 %s", got.ID)
	}
}

func TestSelectTieBreaksAreDeterministic(t *testing.T) {
	a := baseDescriptor()
	a.ID = "b-runner"
	a.Capacity = Resources{CPU: 4, MemoryBytes: 4 << 30, Slots: 2}
	b := baseDescriptor()
	b.ID = "a-runner"
	b.Capacity = Resources{CPU: 4, MemoryBytes: 4 << 30, Slots: 2}
	req := baseRequirements()
	req.MinIsolation = backend.IsolationProcess

	got, err := Select(req, []Descriptor{a, b}, func(d Descriptor) Resources { return d.Capacity })
	if err != nil {
		t.Fatalf("Select 失败：%v", err)
	}
	if got.ID != "a-runner" {
		t.Fatalf("余量相同时应按 ID 字典序，实际 %s", got.ID)
	}
}

func TestSelectPrefersLessSpare(t *testing.T) {
	big := baseDescriptor()
	big.ID = "big"
	big.Capacity = Resources{CPU: 16, MemoryBytes: 32 << 30, Slots: 8}
	small := baseDescriptor()
	small.ID = "small"
	small.Capacity = Resources{CPU: 3, MemoryBytes: 2 << 30, Slots: 2}
	req := baseRequirements()
	req.MinIsolation = backend.IsolationProcess

	got, err := Select(req, []Descriptor{big, small}, func(d Descriptor) Resources { return d.Capacity })
	if err != nil {
		t.Fatalf("Select 失败：%v", err)
	}
	if got.ID != "small" {
		t.Fatalf("应选余量最小的，实际 %s", got.ID)
	}
}

func TestSelectNoCandidateCarriesReasons(t *testing.T) {
	req := baseRequirements()
	req.Capabilities = []delegate.Capability{"gpu"}
	_, err := Select(req, []Descriptor{baseDescriptor()}, func(d Descriptor) Resources { return d.Capacity })
	if !errors.Is(err, ErrNoCandidate) {
		t.Fatalf("应返回 ErrNoCandidate，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "gpu") {
		t.Fatalf("错误应指明缺的能力：%v", err)
	}
}

func TestSelectRejectsMissingAvailableSnapshot(t *testing.T) {
	if _, err := Select(baseRequirements(), []Descriptor{baseDescriptor()}, nil); err == nil {
		t.Fatal("缺可用量快照应报错")
	}
}

func TestMismatchKindVocabulary(t *testing.T) {
	kinds := AllMismatchKinds()
	if len(kinds) != 4 {
		t.Fatalf("类别数 = %d", len(kinds))
	}
	for _, k := range kinds {
		if !k.Valid() {
			t.Fatalf("词表成员 %q 未被 Valid 认可", k)
		}
	}
	if MismatchKind("other").Valid() {
		t.Fatal("词表外类别不应被认可")
	}
	kinds[0] = "mutated"
	if AllMismatchKinds()[0] == "mutated" {
		t.Fatal("AllMismatchKinds 应返回副本")
	}
}

func TestResourcesCoversAndValidate(t *testing.T) {
	if !(Resources{CPU: 2, MemoryBytes: 2, Slots: 2}).Covers(Resources{CPU: 1, MemoryBytes: 2, Slots: 1}) {
		t.Fatal("更大的资源应覆盖更小需求")
	}
	if (Resources{CPU: 1}).Covers(Resources{CPU: 2}) {
		t.Fatal("更小的资源不应覆盖更大需求")
	}
	if err := (Resources{}).Validate(); err != nil {
		t.Fatalf("零值资源应合法：%v", err)
	}
}

// TestWorkspaceKeyNoPipeCollision 回归判据（issue #613）：含分隔符「|」的
// 不同 WorkspaceRef 不得碰撞——既不得被 Descriptor.Validate 误判重复拒收，
// 更不得让 Match 亲和闸假通过（把需求排到不含该工作区的执行体）。
func TestWorkspaceKeyNoPipeCollision(t *testing.T) {
	wsA := artifact.WorkspaceRef{ID: "a|b", Scope: "c", Owner: ""}
	wsB := artifact.WorkspaceRef{ID: "a", Scope: "b|c", Owner: ""}

	// 1. 合法执行体同时声明两个不同工作区：Validate 不得误拒。
	descBoth := baseDescriptor()
	descBoth.Workspaces = []artifact.WorkspaceRef{wsA, wsB}
	if err := descBoth.Validate(); err != nil {
		t.Fatalf("不同工作区含 | 分隔符不得被误判重复：%v", err)
	}

	// 2. 候选只持有 wsB、需求要求 wsA：Match 必须报亲和冲突（不得假通过）。
	descOnlyB := baseDescriptor()
	descOnlyB.Workspaces = []artifact.WorkspaceRef{wsB}
	reqNeedA := baseRequirements()
	reqNeedA.Workspaces = []artifact.WorkspaceRef{wsA}
	v := mustMatch(t, descOnlyB, reqNeedA, descOnlyB.Capacity)
	assertMismatch(t, v, MismatchAffinityConflict, "a|b")
}

func assertMismatch(t *testing.T, v Verdict, kind MismatchKind, detail string) {
	t.Helper()
	if v.OK {
		t.Fatalf("应拒绝，实际通过")
	}
	for _, m := range v.Mismatches {
		if m.Kind == kind && strings.Contains(m.Detail, detail) {
			return
		}
	}
	t.Fatalf("未找到期望原因 %s（%s）：%+v", kind, detail, v.Mismatches)
}
