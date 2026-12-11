package sideeffect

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

import (
	"context"
	"net"
	"os"

	"github.com/oekit/pkg/errors"
)

// OutcomeClass 判定结果分类（Classify 的产出）。
type OutcomeClass int

const (
	// ClassApplied 获得执行权，动作已/应执行。
	ClassApplied OutcomeClass = iota
	// ClassReplayed 动作已完成，直接取回既有结果（幂等回放）。
	ClassReplayed
	// ClassUncertain 结果未知：必须先对账裁决，禁止盲目重试。
	//
	// ★ 超时形态（#686）也归这里：调用返回 deadline exceeded 时，动作
	// **可能已施加也可能没有**——「已施加」这个结论在超时面前不成立。
	// 归到本类即接上存储面的 uncertain 语义（MarkUncertain → Resolve），
	// 宿主不需要另立一套「超时按未施加」的保守假设。
	ClassUncertain
	// ClassContendedClean 正常竞争未施加（资源被他人活持有，err == nil）：
	// 可重试的暂不可执行，**不是失败**——多副本下的常态路径。
	ClassContendedClean
	// ClassFailed 未施加的明确失败：err 携带原因（contended 伴随闸故障、
	// 或未定义结论伴随 error）。
	ClassFailed
)

// classifyConfig 分类面的可注入判据（当前只有超时判定一项）。
type classifyConfig struct {
	// isTimeout 宿主自有的超时判定（额外谓词，与本包默认口径并存）。
	isTimeout func(error) bool
}

// ClassifyOption 分类面的可注入判据项。
type ClassifyOption func(*classifyConfig)

// WithTimeoutPredicate 注入宿主自有的「超时」判定。
//
// 宿主有自定义超时错误类型（不是 context.DeadlineExceeded /
// os.ErrDeadlineExceeded / net.Error.Timeout）时用它补齐——**额外谓词**，
// 不是替换：本包默认口径仍然生效（先问宿主谓词，再问默认口径，两条任一
// 命中即按超时处置）。
//
// 为什么要有注入口：超时形态的判据本仓只认标准库那几种；宿主把「远端
// 504」「网关超时」包成自己的错误类型时，那条错误在本包口径下读不懂
// ⇒ 会被归成「明确失败」⇒ 宿主照着「没施加」重试 ⇒ 重复施加。注入口让
// 宿主把自己的超时类型接进**同一张分类面**，不必各写一套映射。
func WithTimeoutPredicate(fn func(error) bool) ClassifyOption {
	return func(c *classifyConfig) {
		if fn != nil {
			c.isTimeout = fn
		}
	}
}

// IsTimeout 报告 err 是否是「超时 / 截止」形态（#686）。
//
// 默认口径三条：context.DeadlineExceeded、os.ErrDeadlineExceeded、
// net.Error 的 Timeout()。错误链上的包装一并认（errors.Is / errors.As）。
//
// 判据只有这一份：宿主把自己的超时类型接进来时用 ClassifyWith 的
// WithTimeoutPredicate，不要在消费方各写一份「这是不是超时」。
func IsTimeout(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return false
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
//   - **超时优先于 outcome**（#686）：err 是超时形态 ⇒ ClassUncertain
//     （ok=true）——超时使「结论」本身不可信：动作可能已施加也可能没有，
//     「已施加」不能当结论、「明确未施加」同样不能当结论。归到本类即
//     接上存储面 uncertain 语义（MarkUncertain → Resolve/Reconcile），
//     宿主不必再自建「超时 ⇒ 按未施加重试」的保守假设（那种假设在
//     「其实已施加」时会变成重复施加）；
//   - 未定义结论恒 ok=false（err 原样回传），消费方落失败处置。
//
// # 可观测面的一处收窄（#686）
//
// 超时形态此前**没有出口**：Classify 只看 outcome，超时错误在 outcome
// 为 applied 时会被归成 ClassApplied（「已施加」）——那正是「重复施加」
// 的入口。本次把这一类输入的结论改为 ClassUncertain（施加与否不可知）。
// 影响面仅限「err 是超时」的输入；其余输入的结论逐字不变。
func Classify(outcome Outcome, err error) (OutcomeClass, bool) {
	return ClassifyWith(outcome, err)
}

// ClassifyWith 按给定选项把（判定结论, 错误）归成分类（见 Classify 的判据说明）。
//
// 选项形态与本仓其它可注入判据一致（选项名带 XxxOption 后缀，禁裸 Option）：
// 目前只有超时判定一项可注入（WithTimeoutPredicate）。
func ClassifyWith(outcome Outcome, err error, opts ...ClassifyOption) (OutcomeClass, bool) {
	cfg := classifyConfig{}
	for _, o := range opts {
		if o != nil {
			o(&cfg)
		}
	}
	// 超时优先：无论 outcome 说什么，「结论」在超时面前都不可信。
	if IsTimeout(err) || (cfg.isTimeout != nil && cfg.isTimeout(err)) {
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
