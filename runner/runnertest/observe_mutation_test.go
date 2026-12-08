// observe_mutation_test.go —— 观测造假变异：坏宿主必须被套件判红（issue #633）。
//
// 三类造假形态各有红点（对照 runnertest.go 主套件 mutation_test.go 的牙齿纪律）：
//   1. 心跳恒 alive       → probes_all_timeout_is_unknown 红；
//   2. 副作用恒 none      → effects_completed_is_applied 红；
//   3. 分区下误报 expired → probes_all_timeout_is_unknown 红（且 reason 点名 expired）。
// 「只测好实现能过」的用例等于没钉住——判据可能因为整个失灵而绿。

package runnertest

import (
	"strings"
	"testing"
	"time"

	"github.com/yi-nology/goagent-kernel/runner"
)

// TestSuiteCatchesConstantAliveHeartbeat 恒 alive 的观测造假必须被判红。
func TestSuiteCatchesConstantAliveHeartbeat(t *testing.T) {
	bad := ObservationProducer{
		HeartbeatProbes: func(int, int) runner.HeartbeatState { return runner.HeartbeatAlive },
		HeartbeatLease: func(time.Time, time.Time, time.Duration) runner.HeartbeatState {
			return runner.HeartbeatAlive
		},
		Effects: func(runner.EffectEvidence) runner.EffectState { return runner.EffectsNone },
	}
	violations := runObservationChecks(bad)
	if !hasViolation(violations, "probes_all_timeout_is_unknown") {
		t.Fatalf("恒 alive 造假未在「全超时」场景判红——套件没有牙齿（违规表 %v）", violations)
	}
}

// TestSuiteCatchesConstantNoneEffects 恒 none 的观测造假必须被判红。
func TestSuiteCatchesConstantNoneEffects(t *testing.T) {
	bad := ObservationProducer{
		HeartbeatProbes: runner.JudgeHeartbeatProbes,
		HeartbeatLease:  runner.JudgeHeartbeatLease,
		Effects:         func(runner.EffectEvidence) runner.EffectState { return runner.EffectsNone },
	}
	violations := runObservationChecks(bad)
	if !hasViolation(violations, "effects_completed_is_applied") {
		t.Fatalf("恒 none 造假未在「有已完成记录」场景判红——套件没有牙齿（违规表 %v）", violations)
	}
}

// TestSuiteCatchesPartitionMisreportedExpired 分区下把全超时误报成 expired
// 的造假必须被判红——这是代价最高的造假：PlanTransfer 会据此走 direct
// 跳过对账。违规文案必须点名 expired，让宿主照着改。
func TestSuiteCatchesPartitionMisreportedExpired(t *testing.T) {
	bad := ObservationProducer{
		HeartbeatProbes: func(int, int) runner.HeartbeatState { return runner.HeartbeatExpired },
		HeartbeatLease:  runner.JudgeHeartbeatLease,
		Effects:         runner.JudgeEffects,
	}
	violations := runObservationChecks(bad)
	if !hasViolation(violations, "probes_all_timeout_is_unknown") {
		t.Fatalf("误报 expired 造假未在「全超时」场景判红——套件没有牙齿（违规表 %v）", violations)
	}
	for _, v := range violations {
		if strings.Contains(v, "probes_all_timeout_is_unknown") && !strings.Contains(v, string(runner.HeartbeatExpired)) {
			t.Fatalf("误报 expired 的违规文案未点名实得词（%s）——宿主无从照着改", v)
		}
	}
}

// TestSuiteCatchesNilProducer 入口缺失必须硬失败，不得静默通过。
func TestSuiteCatchesNilProducer(t *testing.T) {
	if v := runObservationChecks(ObservationProducer{}); len(v) == 0 {
		t.Fatal("nil 适配面未被判红——套件对「什么都没接」一声不吭")
	}
}

func hasViolation(violations []string, scenario string) bool {
	for _, v := range violations {
		if strings.Contains(v, scenario) {
			return true
		}
	}
	return false
}
