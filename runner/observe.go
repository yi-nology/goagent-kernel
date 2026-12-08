// observe.go —— 观测生产的最小判据面（issue #633）。
//
// PlanTransfer 消费的三方观测（心跳 / 副作用 / 是否已对账）此前**全部由宿主
// 自由填报**：「失联」怎么判（探测几次、超时算什么）、「对账」查什么，没有
// 契约也没有判据函数。坏宿主把 Heartbeat 恒填 alive、Effects 恒填 none 时，
// 六步判据全程绿灯直达 direct 转移——接管一个可能还在跑、副作用未知的
// 执行体，而现有测试无法发现这种「观测造假」。
//
// 本文件给「什么输入序列必须产出哪个观测词」立纯函数判定（与 PlanTransfer
// 同型的判据面）：宿主的探测/对账代码只做采集，**结论词由判定函数出**；
// runnertest 的观测契约套件按同一张表判宿主接入。三个函数共同的纪律：
//
//   - **读不懂落 Unknown，不落 Expired**：分区下的探测全超时与「执行体已死」
//     在探测层面不可区分——判 Expired 会让 PlanTransfer 走 direct（第 6 步）
//     跳过对账，判 Unknown 走 reconcile_first（第 3 步）。误报方向的代价
//     不对称：前者接管在跑的执行体，后者多对一次账。
//   - **对账读不了落 Unknown，不落 None**：查不到 ≠ 没做过；「确认没施加」
//     只能出自**可读且无记录**的账本。
//   - 纯函数：不探测、不查询、不改状态——采集与判定分离，判定可复用可套件判。
package runner

import "time"

// JudgeHeartbeatProbes 探测序列 → 心跳观测词。
//
// 输入是探测的原始计数：probes 总探测次数，answered 其中在预算内应答的次数
// （负数按 0 处理）。结论：
//
//   - answered ≥ 1 ⇒ Alive（有任何应答即存活——探测问的是「还在吗」，
//     不是「健康吗」；部分应答也算应答）；
//   - 其余（全超时 / 没探测过）⇒ Unknown。
//
// **本函数永不产出 Expired**：「过期」只能出自心跳租约的簿记事实
// （见 JudgeHeartbeatLease），不能从「没应答」推断——那正是分区下把
// 失联误报成过期的造假形态。
func JudgeHeartbeatProbes(probes, answered int) HeartbeatState {
	if probes < 0 {
		probes = 0
	}
	if answered < 0 {
		answered = 0
	}
	if answered > probes {
		// 应答数不得超过探测数：超出的部分是采集侧记账错误，钳位到探测数
		//（钳位后仍 >0 才判活——记账错误不得放大成「确定存活」）。
		answered = probes
	}
	if answered > 0 {
		return HeartbeatAlive
	}
	// 全超时与没探测过同词：都是「读不懂」。区别只在宿主的留痕里
	//（探了几次），不在结论词里——结论词只驱动 PlanTransfer 的分路。
	return HeartbeatUnknown
}

// JudgeHeartbeatLease 心跳租约簿记 → 心跳观测词。
//
// 输入：lastBeat 最近一次心跳时刻（零值 = 从未跳过/簿记读不懂）、now 当前
// 时刻、ttl 心跳租约时长。结论：
//
//   - lastBeat 零值 ⇒ Unknown（簿记缺失是「读不懂」，不是「刚过期」）；
//   - now−lastBeat ≤ ttl ⇒ Alive；
//   - 超过 ttl ⇒ Expired（租约簿记事实，允许接管——但不等于执行体已停止，
//     Fence 仍必须挂）。
//
// 与 JudgeHeartbeatProbes 的分工：探测是**主动问**（不可达 = Unknown），
// 簿记是**被动查**（租约过 期 = Expired）。两路结论不一致时取更保守的
// 那个（Unknown 优先）——合成判据由调用方完成，本包不替宿主合成。
func JudgeHeartbeatLease(lastBeat, now time.Time, ttl time.Duration) HeartbeatState {
	if lastBeat.IsZero() {
		return HeartbeatUnknown
	}
	if ttl <= 0 {
		// TTL 非正的簿记无从判「新鲜」：读不懂，不得当永活。
		return HeartbeatUnknown
	}
	if now.Sub(lastBeat) <= ttl {
		return HeartbeatAlive
	}
	return HeartbeatExpired
}

// EffectEvidence 副作用对账的证据面：宿主按幂等键/外部会话查询后的
// **原始计数**（不是结论）。三类证据互斥地由宿主采集，结论词由 JudgeEffects 出。
type EffectEvidence struct {
	// LedgerReadable 对账账本本次是否可读（查询失败 / 超时 = false）。
	LedgerReadable bool
	// Completed 幂等键命中「已完成 / 已施加」终态记录的条数。
	Completed int
	// Unsettled 幂等键存在「未终态」记录的条数（在途 / 结果未知）。
	Unsettled int
}

// JudgeEffects 对账证据 → 副作用观测词。
//
// 结论（次序即优先级，写反的代价写在每行里）：
//
//  1. 账本读不了 ⇒ Unknown——「查不到」不是「没做过」；按 None 放行会让
//     PlanTransfer 直达 direct 并在 Reason 里写「副作用已确认没有」，而真相
//     是这次对账根本没发生；
//  2. 存在未终态记录 ⇒ Unknown——施加到一半 / 结果回不来，只有对账或裁决
//     能定论（PlanTransfer 第 4/5 步）；
//  3. 有已完成记录 ⇒ Applied——接管后不得重置；
//  4. 账本可读且无任何记录 ⇒ None——这是「确认没施加」的唯一合法来源。
func JudgeEffects(ev EffectEvidence) EffectState {
	if !ev.LedgerReadable {
		return EffectsUnknown
	}
	if ev.Unsettled > 0 {
		return EffectsUnknown
	}
	if ev.Completed > 0 {
		return EffectsApplied
	}
	return EffectsNone
}
