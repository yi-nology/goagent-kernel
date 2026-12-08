// observe.go —— 观测生产的**共享契约套件**（issue #633）。
//
// PlanTransfer 的判据面是纯函数，但它消费的三方观测此前由宿主自由填报：
// 坏宿主把心跳恒填 alive、副作用恒填 none，六步判据全程绿灯直达 direct
// 转移。runner.JudgeHeartbeatProbes / JudgeHeartbeatLease / JudgeEffects
// 立了「什么输入序列必须产出哪个词」的判定；本套件把「宿主的观测生产代码
// 必须与判定面同口径」固化成可复跑的子测试——宿主把**自己的**观测生产
// 函数接进来，与判定面逐场景对照，造假形态（恒 alive / 恒 none / 分区下
// 误报 expired）红在具体场景名上。
//
// 范式与 runnertest 主套件同源：**硬失败，不静默跳过**——显式接入即声明
// 「我的观测生产满足判定面」，跳过场景等于把「我没测过」伪装成「我通过了」。

package runnertest

import (
	"fmt"
	"testing"
	"time"

	"github.com/yi-nology/goagent-kernel/runner"
)

// ObservationProducer 宿主的观测生产适配面：把「探测 / 簿记 / 对账」的
// 原始事实变成观测词的那段代码。三个入口与 runner 的三个判定函数一一对应
// ——接进来的是**宿主的真实生产路径**（通常是调判定函数的薄壳；正因为
// 是薄壳，宿主在它前后做的采集才被一并钉住）。
type ObservationProducer struct {
	// HeartbeatProbes 探测序列 → 心跳词（契约：runner.JudgeHeartbeatProbes）。
	HeartbeatProbes func(total, answered int) runner.HeartbeatState
	// HeartbeatLease 心跳租约簿记 → 心跳词（契约：runner.JudgeHeartbeatLease）。
	HeartbeatLease func(lastBeat, now time.Time, ttl time.Duration) runner.HeartbeatState
	// Effects 对账证据 → 副作用词（契约：runner.JudgeEffects）。
	Effects func(ev runner.EffectEvidence) runner.EffectState
}

// observationCheck 一个契约场景：喂原始事实、对照判定面的结论。
type observationCheck struct {
	name string
	// exercise 调宿主的生产函数，返回它给的观测词。
	exercise func(p ObservationProducer) string
	// want 判定面对同一输入的结论（期望宿主逐字一致）。
	want string
	// why 造假形态落在这格的代价（失败文案直说）。
	why string
}

// observationChecks 契约场景全集（判定面同一张表，宿主与判据不分叉）。
func observationChecks() []observationCheck {
	beat := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return []observationCheck{
		{
			name: "probes_answered_is_alive",
			exercise: func(p ObservationProducer) string {
				return string(p.HeartbeatProbes(3, 1))
			},
			want: string(runner.HeartbeatAlive),
			why:  "部分应答也算应答——把「有应答」判成非存活会让 PlanTransfer 去对账一个活着的执行体",
		},
		{
			name: "probes_all_timeout_is_unknown",
			exercise: func(p ObservationProducer) string {
				return string(p.HeartbeatProbes(3, 0))
			},
			want: string(runner.HeartbeatUnknown),
			why:  "分区全超时不得报 expired：判 Expired 会让 PlanTransfer 走 direct 跳过对账，接管一个可能还在跑的执行体",
		},
		{
			name: "probes_never_run_is_unknown",
			exercise: func(p ObservationProducer) string {
				return string(p.HeartbeatProbes(0, 0))
			},
			want: string(runner.HeartbeatUnknown),
			why:  "没探测过 = 读不懂；默认 alive 的宿主在这里显形",
		},
		{
			name: "lease_fresh_is_alive",
			exercise: func(p ObservationProducer) string {
				return string(p.HeartbeatLease(beat, beat.Add(time.Second), time.Minute))
			},
			want: string(runner.HeartbeatAlive),
			why:  "簿记新鲜即存活",
		},
		{
			name: "lease_over_ttl_is_expired",
			exercise: func(p ObservationProducer) string {
				return string(p.HeartbeatLease(beat, beat.Add(2*time.Minute), time.Minute))
			},
			want: string(runner.HeartbeatExpired),
			why:  "过期出自租约簿记事实，允许接管（Fence 仍必须挂）",
		},
		{
			name: "lease_book_missing_is_unknown",
			exercise: func(p ObservationProducer) string {
				return string(p.HeartbeatLease(time.Time{}, beat.Add(time.Second), time.Minute))
			},
			want: string(runner.HeartbeatUnknown),
			why:  "簿记缺失是「读不懂」，不是「刚过期」",
		},
		{
			name: "effects_completed_is_applied",
			exercise: func(p ObservationProducer) string {
				return string(p.Effects(runner.EffectEvidence{LedgerReadable: true, Completed: 1}))
			},
			want: string(runner.EffectsApplied),
			why:  "有已完成记录即已施加——恒填 none 的宿主在这里显形",
		},
		{
			name: "effects_unsettled_is_unknown",
			exercise: func(p ObservationProducer) string {
				return string(p.Effects(runner.EffectEvidence{LedgerReadable: true, Unsettled: 2}))
			},
			want: string(runner.EffectsUnknown),
			why:  "存在未终态记录不得按已知放行——盲目重做会重复施加",
		},
		{
			name: "effects_ledger_unreadable_is_unknown",
			exercise: func(p ObservationProducer) string {
				return string(p.Effects(runner.EffectEvidence{LedgerReadable: false, Completed: 1}))
			},
			want: string(runner.EffectsUnknown),
			why:  "对账读不了 ≠ 没做过；按 none 放行把「没对过账」说成「确认没施加」",
		},
		{
			name: "effects_empty_ledger_is_none",
			exercise: func(p ObservationProducer) string {
				return string(p.Effects(runner.EffectEvidence{LedgerReadable: true}))
			},
			want: string(runner.EffectsNone),
			why:  "「确认没施加」的唯一合法来源：可读且无记录",
		},
	}
}

// runObservationChecks 对照判定面逐场景核宿主生产函数，返回违规描述
// （空切片 = 全部一致）。纯函数：变异测试直接调它断言「坏生产必留痕」。
func runObservationChecks(p ObservationProducer) []string {
	if p.HeartbeatProbes == nil || p.HeartbeatLease == nil || p.Effects == nil {
		return []string{"观测生产适配面缺入口（HeartbeatProbes / HeartbeatLease / Effects 不得为 nil）"}
	}
	var violations []string
	for _, check := range observationChecks() {
		got := check.exercise(p)
		if got != check.want {
			violations = append(violations, fmt.Sprintf("场景 %s：宿主产出 %s，判定面要求 %s——%s",
				check.name, got, check.want, check.why))
		}
	}
	return violations
}

// RunObservation 跑观测生产契约（10 个场景，任一不一致即硬失败）。
func RunObservation(t *testing.T, newProducer func(t *testing.T) ObservationProducer) {
	t.Helper()
	producer := newProducer(t)
	for _, v := range runObservationChecks(producer) {
		t.Errorf("观测生产违反判定面契约: %s", v)
	}
}
