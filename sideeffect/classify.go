package sideeffect

import (
	"context"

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

// Classify 把（判定结论, 错误）归成分类；ok=false = 结论不在词表内
// （存储侧返回了未定义值）——宿主按失败处置，**不得**在此盲调 err.Error()
// （未定义结论可能伴随 nil error，本函数已替消费方把 nil 形态收敛为
// ClassFailed，err 原样传递留待宿主措辞）。
//
// 语义知识（本函数承担的判据）：
//   - **超时/截止优先**（#686）：err 是超时形态时，动作可能已施加也可能
//     没有——归 ClassUncertain（施加与否不可知），**不看 outcome**。
//     理由：超时是「响应没回来」的典型形态，与 ErrOutcomeUnknown 的成文
//     语义同源（远端可能执行了只是回程丢了）；且 OutcomeApplied 零值 = 0，
//     调用方在超时路径上往往只拿到零值 outcome + 超时 err，若先按
//     outcome 映射会误判成「已施加」。判定器见 TimeoutDetector（可注入）。
//   - OutcomeContended 必须分两形态：err == nil ⇒ ClassContendedClean
//     （正常竞争，副作用确定未施加）；err != nil ⇒ ClassFailed（闸出了
//     状况，同样未施加，原因在 err）；
//   - 未定义结论恒 ok=false（err 原样回传），消费方落失败处置。
//
// 超时 → uncertain 的闭环：ClassUncertain 只是分类面出口，真正解除阻塞
// 要走存储面 MarkUncertain → ResolveUncertain（sidetest 的
// 「timeout→uncertain→resolve」用例族）。
func Classify(outcome Outcome, err error) (OutcomeClass, bool) {
	if err != nil && TimeoutDetector(err) {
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

// TimeoutDetector 判定 err 是否是超时/截止形态（施加与否不可知，默认判
// context.DeadlineExceeded）。
//
// 宿主可注入自定义判定：网关 504、客户端读超时的包装链、自研 deadline
// 哨兵等——只要「响应没回来、可能已施加」就应归这一形态。注入点是包级
// 变量（装配期一次），运行期不要改写（并发下改写 Detector 本身没有
// 单一真相源）。自定义判定应 **或上** 默认的 DeadlineExceeded，不要整个
// 替换掉——stdlib 截止是最常见的形态。
var TimeoutDetector = func(err error) bool {
	return errors.Is(err, context.DeadlineExceeded)
}
