package delegate

import "github.com/yi-nology/goagent-kernel/contract"

// ToContractStatus 把 delegate 生命周期映射到 contract 状态词表（#652）：
// Trace/观测读面统一用 contract 一套状态词，外部执行结果可能直接带
// `completed`/`timeout` 等 delegate 词——「delegate 词对应 contract 哪个词」
// 的结论出自词表主人本仓，不再由下游各拼映射表。
//
// 映射口径：
//
//   - LifecycleCompleted → StatusSucceeded（`completed` 在 contract 里对应的
//     就是 succeeded；**不表示结果完整**，完整性另判的语义不因映射丢失）；
//   - LifecycleFailed / LifecycleRejected / LifecycleUnsupported → StatusFailed
//     （Rejected 是需求问题、Unsupported 是能力问题，两者的**区分**留在
//     Lifecycle 词表本身；落到 contract 状态词都是 failed——contract 词表
//     没有 refused/unsupported 档）；
//   - LifecycleTimeout → StatusTimedOut；LifecycleCancelled → StatusCancelled；
//   - 非终局态（Pending/Running）与词表外取值 → StatusRunning（仍是开启中的
//     执行，尚未观测到终态）。
//
// 终局判定用 [Lifecycle.Terminal]（本包既有判据），与映射口径同一份 switch。
func ToContractStatus(l Lifecycle) string {
	switch l {
	case LifecycleCompleted:
		return contract.StatusSucceeded
	case LifecycleFailed, LifecycleRejected, LifecycleUnsupported:
		return contract.StatusFailed
	case LifecycleTimeout:
		return contract.StatusTimedOut
	case LifecycleCancelled:
		return contract.StatusCancelled
	default:
		return contract.StatusRunning
	}
}
