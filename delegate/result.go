package delegate

import (
	"fmt"
	"strings"
	"time"

	"github.com/oekit/pkg/errors"
)

// ErrNotTerminal 结果尚未到达终局态，不能投影成报告词。
var ErrNotTerminal = errors.New("delegate: 结果尚未终局（不能投影成报告词）")

// ErrNegativeUsage 实际用量出现负值（记账缺陷，不得静默归零）。
var ErrNegativeUsage = errors.New("delegate: 实际用量为负（记账缺陷，拒绝入账）")

// Usage 一次执行**实际回报**的用量。
//
// 外部执行体不回报 Usage 是合法形态：那时 Result.Usage 为 nil，配额凭租约
// 回收，**不补零、不写假金额**。nil 与「零用量」是两件事——把前者写成后者
// 会让费用报表出现一批看起来真实存在的零。
type Usage struct {
	// InputTokens 输入 token 数。
	InputTokens int64
	// OutputTokens 输出 token 数。
	OutputTokens int64
	// ToolCalls 工具调用次数。
	ToolCalls int64
	// WallClock 执行墙钟时长。
	WallClock time.Duration
	// AmountMicros 金额（微单位；由宿主按自己的价目换算）。
	AmountMicros int64
}

// Validate 判用量是否自洽（任何一项为负都拒收）。
func (u Usage) Validate() error {
	switch {
	case u.InputTokens < 0:
		return errors.Wrap(ErrNegativeUsage, "delegate: 输入 token 为负")
	case u.OutputTokens < 0:
		return errors.Wrap(ErrNegativeUsage, "delegate: 输出 token 为负")
	case u.ToolCalls < 0:
		return errors.Wrap(ErrNegativeUsage, "delegate: 工具调用次数为负")
	case u.WallClock < 0:
		return errors.Wrap(ErrNegativeUsage, "delegate: 墙钟时长为负")
	case u.AmountMicros < 0:
		return errors.Wrap(ErrNegativeUsage, "delegate: 金额为负")
	default:
		return nil
	}
}

// Result 一次执行的结果（终局态，或执行中的状态快照）。
//
// # 三轴分离
//
// Lifecycle 回答「走到哪了」，Completeness 回答「结果完整吗」，Certainty
// 回答「结果可知吗」。Completeness 只在 Completed 有意义；Certainty 与
// Lifecycle 正交——本地尝试可以已失败，而外部效果仍然未知。
//
// # 七值报告词只是投影
//
// 报告层可以用 Project 投影成 COMPLETED / PARTIAL / …，但投影会丢信息：
// 内部判定必须按三轴，不能拿报告词反推完整性与可知性。
type Result struct {
	// Lifecycle 生命周期。
	Lifecycle Lifecycle
	// Completeness 完整性（只有 Completed 有意义；其余生命周期必须留空）。
	Completeness Completeness
	// Certainty 可知性（必填）。
	Certainty Certainty
	// Summary 一句话结论（Completed 必填）。
	Summary string
	// Failure 失败 / 拒绝 / 不支持的原因（Failed / Rejected / Unsupported 必填）。
	Failure string
	// Missing 缺失面（Completeness=Partial 时必填；哪些字段 / 产物 / 范围未完成）。
	Missing []string
	// Artifacts 产出物引用（路径或标识，原样携带）。
	Artifacts []string
	// Usage 实际用量；nil = 外部未回报（不得补零）。
	Usage *Usage
}

// Validate 判结果是否自洽。
//
// 判据（不满足即报错，不静默补全）：
//
//   - 生命周期与可知性都在词表内；
//   - Completed 必须有 Summary、不得带 Failure；必须声明完整或部分完成，
//     部分完成必须携带缺失面，完整完成不得携带缺失面；
//   - Failed / Rejected / Unsupported 必须有原因（没有原因无从决定重试、
//     改需求还是补能力）；
//   - 非 Completed 的生命周期不得声明完整性（完整性只对完成有意义）；
//   - 实际用量出现负值即拒收（不得静默归零）。
func (r Result) Validate() error {
	if !r.Lifecycle.Valid() {
		return errors.New("delegate: 结果的生命周期不在词表内")
	}
	if !r.Certainty.Valid() {
		return errors.New("delegate: 结果没有显式声明可知性（Known / Uncertain 必填）")
	}
	if r.Usage != nil {
		if err := r.Usage.Validate(); err != nil {
			return err
		}
	}
	switch r.Lifecycle {
	case LifecycleCompleted:
		if strings.TrimSpace(r.Summary) == "" {
			return errors.New("delegate: Completed 的结果没有结论——说不出做了什么，无法使用")
		}
		if strings.TrimSpace(r.Failure) != "" {
			return errors.New("delegate: Completed 的结果带了 Failure（双方对「完成」的理解不一致）")
		}
		if !r.Completeness.Valid() {
			return errors.New("delegate: Completed 的结果必须声明完整或部分完成（不能留空）")
		}
		if r.Completeness == CompletenessPartial && !hasNonEmpty(r.Missing) {
			return errors.New("delegate: Partial 的结果没有缺失面——部分完成必须说清哪些没做")
		}
		if r.Completeness == CompletenessFull && hasNonEmpty(r.Missing) {
			return errors.New("delegate: Full 的结果带了缺失面（自相矛盾）")
		}
	case LifecycleFailed, LifecycleRejected, LifecycleUnsupported:
		if strings.TrimSpace(r.Failure) == "" {
			return errors.New("delegate: " + string(r.Lifecycle) + " 的结果没有原因——重试、改需求还是补能力无从决定")
		}
		return nonCompletedIntegrityError(r)
	case LifecycleTimeout, LifecycleCancelled:
		return nonCompletedIntegrityError(r)
	case LifecyclePending, LifecycleRunning:
		return nonCompletedIntegrityError(r)
	}
	return nil
}

// nonCompletedIntegrityError 非 Completed 生命周期不得声明完整性 / 携带缺失面。
//
// 完整性只对「完成」有意义：给失败或超时配一个 full/partial，会让下游把
// 「没做完」读成「做完了但缺几项」——两者处置不同。
func nonCompletedIntegrityError(r Result) error {
	if r.Completeness != "" {
		return fmt.Errorf("delegate: %s 的结果不得声明完整性（%s）", r.Lifecycle, r.Completeness)
	}
	if hasNonEmpty(r.Missing) {
		return fmt.Errorf("delegate: %s 的结果不得携带缺失面", r.Lifecycle)
	}
	return nil
}

// RequiresReconcile 结果是否未知、必须先对账。
//
// 未知态不是失败：把它当失败会触发一次可能重复的副作用。对账前禁止
// 换代重试；对账查不到就保持未知，不猜成功也不猜失败。
func (r Result) RequiresReconcile() bool { return r.Certainty == CertaintyUncertain }

// hasNonEmpty 缺失面里是否至少有一项非空。
func hasNonEmpty(items []string) bool {
	for _, item := range items {
		if strings.TrimSpace(item) != "" {
			return true
		}
	}
	return false
}

// ── 报告词投影 ──────────────────────────────────────────────────────────

// Report 报告层使用的执行结果词。
//
// 它是 Result 三轴的一个**投影**，不是词表本体：投影可以丢信息，判据不行。
// 比下游要求的多一个 REJECTED——把「执行方判定不该做」投影成 FAILED 会让
// 委托方去修一个不存在的缺陷（这正是三值回执当初拒绝合并的那一条）。
type Report string

const (
	// ReportCompleted 完整成功（Completed + Full + Known）。
	ReportCompleted Report = "COMPLETED"
	// ReportPartial 部分完成（Completed + Partial + Known）。
	ReportPartial Report = "PARTIAL"
	// ReportFailed 失败（Failed + Known）。
	ReportFailed Report = "FAILED"
	// ReportTimeout 超时（Timeout + Known）。
	ReportTimeout Report = "TIMEOUT"
	// ReportCancelled 已取消（Cancelled + Known）。
	ReportCancelled Report = "CANCELLED"
	// ReportRejected 执行方拒绝（Rejected + Known；**不得**并入 FAILED）。
	ReportRejected Report = "REJECTED"
	// ReportUnsupported 能力缺失（Unsupported + Known；**不得**并入 FAILED）。
	ReportUnsupported Report = "UNSUPPORTED"
	// ReportUncertain 结果未知（任意生命周期 + Uncertain；只表示可知性）。
	ReportUncertain Report = "UNCERTAIN"
)

// Valid 报告词是否在词表内。
func (r Report) Valid() bool {
	switch r {
	case ReportCompleted, ReportPartial, ReportFailed, ReportTimeout,
		ReportCancelled, ReportRejected, ReportUnsupported, ReportUncertain:
		return true
	default:
		return false
	}
}

// AllReports 返回报告词表的全部取值（新切片，调用方可安全修改）。
//
// 与 Valid 的成员集合**双向一致**：枚举里的每个值都 Valid，Valid 为真的值
// 必须都能在枚举里找到（宿主据此渲染选项 / 校验输入，不必手抄）。
func AllReports() []Report {
	return []Report{
		ReportCompleted, ReportPartial, ReportFailed, ReportTimeout,
		ReportCancelled, ReportRejected, ReportUnsupported, ReportUncertain,
	}
}

// Project 把结果投影成报告词。
//
// 次序有讲究：**Unknown 优先**——只要 Certainty=Uncertain，无论生命周期是什么
// 都投影成 UNCERTAIN。把「未知」投影成 COMPLETED 是把不确定说成确定，
// 正是本仓最贵的失真形态。非终局态不投影（返回 ErrNotTerminal）。
func (r Result) Project() (Report, error) {
	if err := r.Validate(); err != nil {
		return "", err
	}
	if !r.Lifecycle.Terminal() {
		return "", errors.Wrap(ErrNotTerminal, "delegate: 生命周期 "+string(r.Lifecycle)+" 尚未终局")
	}
	if r.Certainty == CertaintyUncertain {
		return ReportUncertain, nil
	}
	switch r.Lifecycle {
	case LifecycleCompleted:
		if r.Completeness == CompletenessPartial {
			return ReportPartial, nil
		}
		return ReportCompleted, nil
	case LifecycleFailed:
		return ReportFailed, nil
	case LifecycleTimeout:
		return ReportTimeout, nil
	case LifecycleCancelled:
		return ReportCancelled, nil
	case LifecycleRejected:
		return ReportRejected, nil
	case LifecycleUnsupported:
		return ReportUnsupported, nil
	default:
		// Terminal() 已排除非终局态；走到这里说明词表与投影分叉了。
		return "", errors.New("delegate: 生命周期与报告词投影不一致（" + string(r.Lifecycle) + "）")
	}
}
