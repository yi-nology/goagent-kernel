// observe_test.go —— 观测生产判据面的正负用例（issue #633）。
//
// 判据是纯函数，用例钉三件事：① 每个输入序列必须产出哪个词（正表）；
// ② 两个 fail-closed 方向（全超时不得落 expired、账本读不了不得落 none）；
// ③ 判定面接进 PlanTransfer 后的端到端分路——分区探测全超时 ⇒ Unknown ⇒
// reconcile_first（而不是 expired ⇒ direct）。
package runner

import (
	"testing"
	"time"
)

func TestJudgeHeartbeatProbes(t *testing.T) {
	cases := []struct {
		probes, answered int
		want             HeartbeatState
	}{
		{3, 1, HeartbeatAlive},     // 部分应答也算应答
		{1, 1, HeartbeatAlive},     // 一次应答即存活
		{3, 3, HeartbeatAlive},     // 全应答
		{3, 0, HeartbeatUnknown},   // 全超时：失联读不懂，不得判 expired
		{0, 0, HeartbeatUnknown},   // 没探测过：读不懂
		{-1, -1, HeartbeatUnknown}, // 负数按 0（读不懂），不得 panic 或判活
		{5, -2, HeartbeatUnknown},  // 应答数非法按 0
	}
	for _, tc := range cases {
		if got := JudgeHeartbeatProbes(tc.probes, tc.answered); got != tc.want {
			t.Errorf("JudgeHeartbeatProbes(%d, %d) = %s，期望 %s", tc.probes, tc.answered, got, tc.want)
		}
	}
}

func TestJudgeHeartbeatProbesNeverProducesExpired(t *testing.T) {
	// 造假形态的封口：无论探测序列多惨，判定面不得产出 Expired——
	// 「过期」只能出自租约簿记（JudgeHeartbeatLease）。
	for _, tc := range [][2]int{{1, 0}, {10, 0}, {0, 0}} {
		if got := JudgeHeartbeatProbes(tc[0], tc[1]); got == HeartbeatExpired {
			t.Fatalf("探测序列 (%d, %d) 竟产出 expired——失联被说成过期，PlanTransfer 会跳过对账", tc[0], tc[1])
		}
	}
}

func TestJudgeHeartbeatLease(t *testing.T) {
	beat := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name          string
		lastBeat, now time.Time
		ttl           time.Duration
		want          HeartbeatState
	}{
		{"fresh", beat, beat.Add(time.Second), time.Minute, HeartbeatAlive},
		{"boundary", beat, beat.Add(time.Minute), time.Minute, HeartbeatAlive}, // ≤ ttl 算新鲜
		{"expired", beat, beat.Add(time.Minute + time.Second), time.Minute, HeartbeatExpired},
		{"missing", time.Time{}, beat.Add(time.Second), time.Minute, HeartbeatUnknown}, // 簿记缺失 ≠ 刚过期
		{"bad_ttl", beat, beat.Add(time.Second), 0, HeartbeatUnknown},                  // TTL 非正无从判新鲜
	}
	for _, tc := range cases {
		if got := JudgeHeartbeatLease(tc.lastBeat, tc.now, tc.ttl); got != tc.want {
			t.Errorf("%s: JudgeHeartbeatLease = %s，期望 %s", tc.name, got, tc.want)
		}
	}
}

func TestJudgeEffects(t *testing.T) {
	cases := []struct {
		name string
		ev   EffectEvidence
		want EffectState
	}{
		{"completed", EffectEvidence{LedgerReadable: true, Completed: 1}, EffectsApplied},
		{"completed_wins_over_old_unsettled", EffectEvidence{LedgerReadable: true, Completed: 2, Unsettled: 1}, EffectsUnknown},
		{"unsettled", EffectEvidence{LedgerReadable: true, Unsettled: 1}, EffectsUnknown},
		{"unreadable_with_records", EffectEvidence{Completed: 1}, EffectsUnknown}, // 读不了 ≠ 没做过
		{"unreadable_empty", EffectEvidence{}, EffectsUnknown},
		{"empty_ledger", EffectEvidence{LedgerReadable: true}, EffectsNone}, // 「确认没施加」的唯一来源
	}
	for _, tc := range cases {
		if got := JudgeEffects(tc.ev); got != tc.want {
			t.Errorf("%s: JudgeEffects(%+v) = %s，期望 %s", tc.name, tc.ev, got, tc.want)
		}
	}
}

// TestObservationJudgmentDrivesPlanTransfer 端到端：分区探测全超时经判定面
// 产出 Unknown ⇒ PlanTransfer 走 reconcile_first；同场景若被误报成 expired
// 则走 direct+fence——两条分路必须可分辨（断言打在差异上）。
func TestObservationJudgmentDrivesPlanTransfer(t *testing.T) {
	in := baseTransfer()
	in.Heartbeat = JudgeHeartbeatProbes(3, 0)                       // 分区：全超时
	in.Effects = JudgeEffects(EffectEvidence{LedgerReadable: true}) // 可读空账：确认没施加
	d, err := PlanTransfer(in)
	if err != nil {
		t.Fatal(err)
	}
	if d.Action != TransferReconcileFirst {
		t.Fatalf("分区失联（unknown）应先对账，实得 %s（%s）", d.Action, d.Reason)
	}

	in.Heartbeat = HeartbeatExpired // 同场景误报 expired 的分路对照
	misreported, err := PlanTransfer(in)
	if err != nil {
		t.Fatal(err)
	}
	if misreported.Action != TransferDirect || !misreported.RequiresFence {
		t.Fatalf("误报 expired 应走 direct+fence（对照分路），实得 %+v", misreported)
	}
}
