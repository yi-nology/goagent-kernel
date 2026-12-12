package checkpoint

import (
	"github.com/oekit/pkg/errors"
	"github.com/oekit/pkg/seqgate"
)

// SeqGate 同一 RunID 的快照序号单调闸：拒绝回写不更新的快照。
//
// # 机制单源在上游（pkg v0.80.0 起）
//
// 闸的**机制**（按键单调序号 + 在途精确回滚）已单源上提到
// github.com/oekit/pkg/seqgate（收编自本仓 #664 的原实现，pkg#766）⇒ 本包
// 只保留**编排层薄封装**，三件事各归其位：
//
//   - 编排键 RunID → 上游的「键」（字符串口径；非字符串标识由调用方归一）；
//   - 快照 Snapshot{RunID, Seq} → 上游的 (键, 序号)；
//   - 上游 seqgate.ErrStaleSeq → **映射回本包 ErrStaleSeq**。
//
// 判定语义**逐字不变**：上游包随迁了本包的既有用例（pkg/seqgate/seqgate_test.go），
// 本包的编排层用例（seqgate_inflight_test.go / seqgate_regression_test.go /
// seed_test.go）继续守「编排语义不回归」——零回归是本包对外承诺的依据。
//
// # 为什么需要它
//
// 真实故障模式不是「有人故意写旧快照」，而是**并发落库乱序**：编排按步骤并发推进，
// 第 N+1 步的快照先落库、第 N 步的慢写随后到达，把新状态覆盖成旧状态。
// 结果是恢复点静默回退——不报错，只在下一次崩溃时让已完成的步骤重跑。
// 这个 bug 极难定位，且**纯靠 Store 的幂等实现挡不住**（两次写都是合法的）。
//
// # 局限：它是进程内的，而本包的立论是崩溃恢复
//
// 零值不可用，请用 NewSeqGate。
//
// SeqGate 的记录只在进程内存里。**进程重启后它是空的**——此时上一进程写下的
// 「陈旧快照」（例如慢写终于落地的旧值）会被畅通无阻地写入，
// 正是本包要防的「恢复点静默回退」。
//
// 补救是宿主在重启后用 Store.Load 把最新快照灌进来：用 Seed。
// 不灌就等于放弃了这道闸——这不是「闸没生效」，是**闸被重置后没人告知**。
//
// # 两个哨兵不是同一个值
//
// checkpoint.ErrStaleSeq 与 seqgate.ErrStaleSeq **各自独立**：本包刻意不把上游
// 哨兵透出去，以保住本包 Stable 的哨兵身份与既有错误文案 ⇒
// errors.Is(err, checkpoint.ErrStaleSeq) 为真；
// errors.Is(err, seqgate.ErrStaleSeq) 为**假**。
// 宿主请只判本包哨兵——这是本包自 v0.33.0 起的稳定承诺。
type SeqGate struct {
	g *seqgate.Gate
}

// NewSeqGate 构造单调闸。
func NewSeqGate() *SeqGate {
	return &SeqGate{g: seqgate.NewGate()}
}

// Seed 用**已持久化的**快照初始化序号基线。宿主重启后必须调用一次，
// 做法是 Store.Load 拿到最新快照后灌进来。
//
// seq <= 0 视为无基线（直接忽略），避免用「零快照」把闸误设成已有记录。
// 幂等：以同一个快照重复 Seed 结果相同。
func (g *SeqGate) Seed(runID string, seq uint64) {
	g.g.Seed(runID, seq)
}

// Accept 校验并记录快照序号。
//
// 首个快照（seq > 0 且无历史）恒通过；此后要求 seq **严格大于**该 RunID 的历史最大值。
// 返回 ErrStaleSeq 时**不记录**，调用方应丢弃该次落库。
//
// seq == 0 视为「未初始化序号」，不参与单调判定，直接通过。
//
// # 调用顺序（重要）
//
// Accept 只保证「不倒退」，它**不保证「已落库」**——落库成败由 Store 决定。
// 因此正确顺序是 Accept → Store.Save，**成功则 Commit、失败则 Release 回滚**：
//
//	gate.Accept(s)   // 挡住并发的陈旧写
//	if err := store.Save(ctx, s); err != nil {
//	    gate.Release(s.RunID, s.Seq) // 不回滚的话闸会跑到实际存储前面，
//	    return err                    // 同序号重试将被判为陈旧而永远写不进去
//	}
//	gate.Commit(s.RunID, s.Seq)      // 已落库 ⇒ 从在途集摘除（否则在途集无界增长）
//
// 不回滚的真实后果不是「多花一个序号」，而是**这个 run 从此卡死**：闸认为
// seq=N 已落库，实际没有；重试 N 被拒、跳过 N 又留下一条永远补不回来的空洞。
//
// ⚠️ **漏调 Commit 的后果**（issue #724 的 ②）：已落库的序号永远留在在途集里
// ⇒ 长 run 下在途集无界增长（确定性内存增长），且「在途」这一语义本身失真
// （在途集里混着早已落库的序号）。
func (g *SeqGate) Accept(s Snapshot) error {
	if err := g.g.Accept(s.RunID, s.Seq); err != nil {
		// 上游哨兵只作**分类映射的来源**：本包对外仍回本包哨兵
		//（保住 Stable 承诺与既有错误文案）。
		if errors.Is(err, seqgate.ErrStaleSeq) {
			return ErrStaleSeq
		}
		return err
	}
	return nil
}

// Last 返回该 RunID 当前的**地板**（= 已落库地板与剩余在途值的较大者；
// 无记录返回 0）。
//
// 「地板」是判定依据（Accept 要求序号**严格大于**它）：已落库地板由 Seed / Commit
// 建立且**永不因回滚而消失**（issue #724 的 ①）；在途值是尚未宣布成败的序号。
func (g *SeqGate) Last(runID string) uint64 {
	return g.g.Last(runID)
}

// Release 回滚一次已接受但**未成功落库**的序号，使同序号可以重试。
//
// 返回 true 表示 seq 是当前最大值且地板已回落到剩下的最大在途值（全无则删记录）；
// 返回 false 表示该序号**不是当前最大值**（已被更高序号取代），或从未 Accept /
// 已被重复回滚。
//
// # 任意回滚顺序都成立（issue #216）
//
// 在途序号按 RunID 记**多格**（升序切片），Release 只移除 seq 对应那一格；
// 它是否当前最大值只决定返回值与 last 是否回落。高于 seq 的在途格不受影响，
// 低于 seq 的在途格也不会被误当新地板——所以两次并发失败无论先回滚谁，
// 最终地板都回到「最后一次成功落库的序号」，两次重试都能通过。
//
// 被取代的 seq 回滚时虽然返回 false（当前最大值未变），它的在途格**仍会被移除**：
// 调用方说它没落库成功，日后更高序号也失败回滚时就不能把地板停在它上面
// ——那正是单格 prev 把 run 卡死的形态。重复回滚同一序号是正常形态，no-op。
//
// # 回滚到已落库地板，不是清零
//
// 这里退回到剩余的**最大在途值**与**已落库地板**的较大者，而不是把记录删掉：
// 删记录会把上一个已成功落库的序号一起抹掉，闸的地板从 5 跌到「无」，于是
// seq=3 的陈旧慢写畅通无阻——恢复点静默回退，正是本闸要防的那件事。
//
// **已落库地板永不因回滚而消失**（issue #724 的 ①）：Seed 建立的基线曾在
// 「在途集归空」时被一并删掉 ⇒ 重启回灌后的第一次落库抖动就打开了窗口。
func (g *SeqGate) Release(runID string, seq uint64) bool {
	return g.g.Release(runID, seq)
}

// Commit 宣布该序号**已成功落库**：把它从在途集摘除，并把它抬成该 RunID 的
// 已落库地板。
//
// 返回 true 表示 seq 确实在途、已被认领；返回 false 表示 seq 不在途
// （从未 Accept / 已被 Release / 已被重复 Commit）。
//
// # 为什么必须有这个出口（issue #724 的 ②）
//
// 没有它，已落库的序号**永远留在在途集里**——在途集在长 run 下无界增长
// （确定性内存增长），且「在途」这一语义本身失真（在途集里混着早已落库的序号）。
//
// # 语义
//
//   - 已落库地板**只升不降**：Commit 不会让任何更早的已落库地板失效；
//   - 摘除后地板**不跌**：地板回落到剩余在途值与已落库地板的较大者
//     ⇒ 地板永远不跌破已落库地板；
//   - Commit 与 Release 互斥：Commit 之后该序号不再在途，Release 它是 no-op。
func (g *SeqGate) Commit(runID string, seq uint64) bool {
	return g.g.Commit(runID, seq)
}
