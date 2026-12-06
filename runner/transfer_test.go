package runner

import (
	"strings"
	"testing"

	"github.com/yi-nology/goagent-kernel/backend"
	"github.com/yi-nology/goagent-kernel/delegate"
)

func baseTransfer() TransferInput {
	return TransferInput{
		OldRunner:     "exec-old",
		NewRunner:     "exec-new",
		OldEpoch:      3,
		Heartbeat:     HeartbeatExpired,
		Effects:       EffectsNone,
		NewDescriptor: baseDescriptor(),
		Requirements:  baseRequirements(),
		Available:     baseDescriptor().Capacity,
	}
}

func TestPlanTransferKeepWhenSameRunner(t *testing.T) {
	in := baseTransfer()
	in.NewRunner = in.OldRunner
	d, err := PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	if d.Action != TransferKeep || d.RequiresFence {
		t.Fatalf("同执行体应 keep 且不要求栅栏：%+v", d)
	}
}

func TestPlanTransferRejectsMismatchedRunner(t *testing.T) {
	in := baseTransfer()
	in.Requirements.Capabilities = []delegate.Capability{"gpu"}
	d, err := PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	if d.Action != TransferReject || len(d.Mismatches) == 0 || d.RequiresFence {
		t.Fatalf("不满足要求应 reject 且不带栅栏：%+v", d)
	}
	if !strings.Contains(d.Reason, "gpu") {
		t.Fatalf("拒绝原因应指明缺的能力：%s", d.Reason)
	}
}

func TestPlanTransferUnknownHeartbeatReconcilesFirst(t *testing.T) {
	in := baseTransfer()
	in.Heartbeat = HeartbeatUnknown
	in.Effects = EffectsApplied // 即使副作用已知，心跳未知也不能直接接管
	d, err := PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	if d.Action != TransferReconcileFirst || d.RequiresFence {
		t.Fatalf("心跳未知应先对账：%+v", d)
	}
}

func TestPlanTransferUnknownEffectsReconcilesThenAdjudicates(t *testing.T) {
	in := baseTransfer()
	in.Effects = EffectsUnknown

	d, err := PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	if d.Action != TransferReconcileFirst {
		t.Fatalf("未对账的未知副作用应先对账：%+v", d)
	}

	in.Reconciled = true
	d, err = PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	if d.Action != TransferAdjudicateFirst {
		t.Fatalf("对账后仍未知应裁决：%+v", d)
	}
}

func TestPlanTransferDirectRequiresFence(t *testing.T) {
	cases := []struct {
		name      string
		heartbeat HeartbeatState
		effects   EffectState
	}{
		{"过期且无副作用", HeartbeatExpired, EffectsNone},
		{"过期且副作用已施加", HeartbeatExpired, EffectsApplied},
		{"存活且无副作用", HeartbeatAlive, EffectsNone},
		{"存活且副作用已施加", HeartbeatAlive, EffectsApplied},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := baseTransfer()
			in.Heartbeat = tc.heartbeat
			in.Effects = tc.effects
			d, err := PlanTransfer(in)
			if err != nil {
				t.Fatalf("PlanTransfer 失败：%v", err)
			}
			if d.Action != TransferDirect || !d.RequiresFence {
				t.Fatalf("直接转移必须要求栅栏：%+v", d)
			}
			if tc.effects == EffectsApplied && !strings.Contains(d.Reason, "不得重置") {
				t.Fatalf("副作用已施加时理由应说明不重置：%s", d.Reason)
			}
			if tc.heartbeat == HeartbeatAlive && !strings.Contains(d.Reason, "栅栏") {
				t.Fatalf("旧执行体存活时理由应说明栅栏：%s", d.Reason)
			}
		})
	}
}

func TestPlanTransferRejectsInvalidInputs(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*TransferInput)
	}{
		{"缺旧执行体", func(in *TransferInput) { in.OldRunner = " " }},
		{"缺新执行体", func(in *TransferInput) { in.NewRunner = "" }},
		{"缺旧代次", func(in *TransferInput) { in.OldEpoch = 0 }},
		{"心跳词表外", func(in *TransferInput) { in.Heartbeat = HeartbeatState("maybe") }},
		{"副作用词表外", func(in *TransferInput) { in.Effects = EffectState("maybe") }},
		{"新执行体声明非法", func(in *TransferInput) { in.NewDescriptor.ID = "" }},
		{"要求非法", func(in *TransferInput) { in.Requirements.MinIsolation = backend.Isolation(99) }},
		{"可用量非法", func(in *TransferInput) { in.Available.CPU = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := baseTransfer()
			tc.mut(&in)
			if _, err := PlanTransfer(in); err == nil {
				t.Fatal("应报错")
			}
		})
	}
}

func TestPlanTransferIsDeterministic(t *testing.T) {
	in := baseTransfer()
	first, err := PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	second, err := PlanTransfer(in)
	if err != nil {
		t.Fatalf("PlanTransfer 失败：%v", err)
	}
	if first.Action != second.Action || first.RequiresFence != second.RequiresFence || first.Reason != second.Reason {
		t.Fatalf("两次判定不同：%+v vs %+v", first, second)
	}
}

func TestTransferVocabularies(t *testing.T) {
	for _, h := range AllHeartbeatStates() {
		if !h.Valid() {
			t.Fatalf("心跳词表成员 %q 未被 Valid 认可", h)
		}
	}
	for _, e := range AllEffectStates() {
		if !e.Valid() {
			t.Fatalf("副作用词表成员 %q 未被 Valid 认可", e)
		}
	}
	for _, a := range AllTransferActions() {
		if !a.Valid() {
			t.Fatalf("转移动作词表成员 %q 未被 Valid 认可", a)
		}
	}
	if HeartbeatState("x").Valid() || EffectState("x").Valid() || TransferAction("x").Valid() {
		t.Fatal("词表外取值不应被认可")
	}
	hs := AllHeartbeatStates()
	hs[0] = "mutated"
	if AllHeartbeatStates()[0] == "mutated" {
		t.Fatal("AllHeartbeatStates 应返回副本")
	}
}
