package sideeffect

import (
	"context"
	"net"
	"os"

	"github.com/oekit/pkg/errors"
)

// classify.go —— 判定结果的**分类面**（#656-K 单源件）。
//
// 下游消费 Outcome 时要分两类知识：一类是宿主语义（怎么措辞、回喂什么
// 文本），一类是**本仓语义**——contended 的正常路径刻意不带 error
//（runner.go：资源被他人活持有是常态，不是故障）、未定义结论可能伴随
// nil error（盲调 err.Error() 即空指针 Panic）。这两条此前硬编码在下游
// 映射里（注释自警「不能盲调」），每个消费方都要重学一遍——单源到词表
// 主人本包。
//
// 生命周期: Experimental（v0.93.0 新增，随消费方打磨定级）。

// OutcomeClass 判定结果分类（Classify 的产出）。
type OutcomeClass int

const (
	// ClassApplied 获得执行权，动作已/应执行。
	ClassApplied OutcomeClass = iota
	// ClassReplayed 动作已完成，直接取回既有结果（幂等回放）。
	ClassReplayed
	// ClassUncertain 结果未知：必须先对账裁决，禁止盲目重试。
	ClassUncertain
	// ClassContendedClean 正常竞争未施加（资源被他人活持有，err == nil）：
	// 可重试的暂不可执行，**不是失败**——多副本下的常态路径。
	ClassContendedClean
	// ClassFailed 未施加的明确失败：err 携带原因（contended 伴随闸故障、
	// 或未定义结论伴随 error）。
	ClassFailed
)

// IsTimeout 默认的超时判定：context 截止（context.DeadlineExceeded）、
// os.ErrDeadlineExceeded，以及 net.Error 的 Timeout() 形态。
//
// # 为什么超时必须单独判
//
// 超时的真实语义是「**施加与否不可知**」：请求可能根本没送到远端，
// 也可能远端**执行了**、只是响应在回程丢了。这两种事实在调用方看来完全一样。
// 而「按未施加重试」与「按已施加重试」两种口径并存时，
// 前者会把「可能已经做过的动作」再做一遍——**重复施加的入口就在这里**。
//
// 这与本仓反复强调的同一条纪律一致：**没结论必须是可观测的状态，
// 不是让下游自己挑一个默认值**。
func IsTimeout(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return netErr.Timeout()
	}
	return false
}

// ClassifyWith 与 Classify 同口径，但**多一条超时投影**：
// err 被判为超时 ⇒ 归入 ClassUncertain（施加与否不可知 ⇒ 先对账，禁止盲目重试）。
//
// 宿主的超时未必是 context.DeadlineExceeded（可能是自有的错误类型，
// 例如网关返回的 504 包装错误）⇒ 「什么算超时」由宿主注入，不必改本包；
// 默认口径见 IsTimeout。
//
// isTimeout 为 nil 时不启用超时投影（等价于 Classify 的既有口径）。
func ClassifyWith(outcome Outcome, err error, isTimeout func(error) bool) (OutcomeClass, bool) {
	// 超时优先于 outcome：超时的含义是「施加与否不可知」，
	// 与「这次拿到了执行权 / 这次被竞争挡住」无关——
	// 调用方看到的是「不知道」，处置只能是先对账，禁止盲目重试。
	if isTimeout != nil && isTimeout(err) {
		return ClassUncertain, true
	}
	switch outcome {
	case OutcomeApplied:
		return ClassApplied, true
	case OutcomeReplayed:
		return ClassReplayed, true
	case OutcomeUncertain:
		return ClassUncertain, true
	case OutcomeContended:
		if err == nil {
			return ClassContendedClean, true
		}
		return ClassFailed, true
	default:
		return 0, false
	}
}

// Classify 把（判定结论, 错误）归成分类；ok=false = 结论不在词表内
// （存储侧返回了未定义值）——宿主按失败处置，**不得**在此盲调 err.Error()
// （未定义结论可能伴随 nil error，本函数已替消费方把 nil 形态收敛为
// ClassFailed，err 原样传递留待宿主措辞）。
//
// 语义知识（本函数承担的判据）：
//   - OutcomeContended 必须分两形态：err == nil ⇒ ClassContendedClean
//     （正常竞争，副作用确定未施加）；err != nil ⇒ ClassFailed（闸出了
//     状况，同样未施加，原因在 err）；
//   - 未定义结论恒 ok=false（err 原样回传），消费方落失败处置。
//
// # 超时形态为什么走另一个入口（#686）
//
// 超时（施加与否不可知）在分类面有对应出口，但它**不在本函数的默认口径里**：
// 本函数是 Stable 包的既有导出符号，改它的可观测语义属 api-compat.md 定义的
// 「改语义」（breaking）⇒ 须在 minor 版本边界带 BREAKING 段发布，不能在
// 一个补丁版本里静默改掉。
//
// ⇒ 超时投影由 **ClassifyWith** 承担（additive）：宿主显式选择分类口径，
// 迁移路径见 docs/error-semantics.md 的「sideeffect · 分类面」一节。
func Classify(outcome Outcome, err error) (OutcomeClass, bool) {
	switch outcome {
	case OutcomeApplied:
		return ClassApplied, true
	case OutcomeReplayed:
		return ClassReplayed, true
	case OutcomeUncertain:
		return ClassUncertain, true
	case OutcomeContended:
		if err == nil {
			return ClassContendedClean, true
		}
		return ClassFailed, true
	default:
		return 0, false
	}
}
