package sideeffect

import (
	"context"
	"fmt"
	"net"
	"os"
	"testing"

	"github.com/oekit/pkg/errors"
)

// TestClassify #656-K：分类面判据钉子——contended 双形态与「未定义结论
// 不盲调」两条本仓语义知识单源。
func TestClassify(t *testing.T) {
	gateErr := errors.New("pg: 闸不可用")
	tests := []struct {
		outcome Outcome
		err     error
		want    OutcomeClass
		ok      bool
	}{
		{OutcomeApplied, nil, ClassApplied, true},
		{OutcomeReplayed, nil, ClassReplayed, true},
		{OutcomeUncertain, nil, ClassUncertain, true},
		// contended 双形态：正常竞争（nil err）≠ 闸故障
		{OutcomeContended, nil, ClassContendedClean, true},
		{OutcomeContended, gateErr, ClassFailed, true},
		// 未定义结论：恒 ok=false（err 可能是 nil，消费方不得盲调）
		{Outcome(99), nil, 0, false},
		{Outcome(99), gateErr, 0, false},
	}
	for _, tt := range tests {
		got, ok := Classify(tt.outcome, tt.err)
		if got != tt.want || ok != tt.ok {
			t.Errorf("Classify(%d, %v) = (%d, %v)，want (%d, %v)", tt.outcome, tt.err, got, ok, tt.want, tt.ok)
		}
	}
}

// timeoutError 冒充 net.Error 的超时形态（Timeout() 为真）。
type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

// TestClassifyTimeoutProjection #686：超时的分类面投影——
// 「施加与否不可知」必须归入 ClassUncertain（先对账，禁止盲目重试），
// 而不是按 outcome 的字面含义放行。
//
// 投影由 ClassifyWith 承担（additive）；Classify 的既有口径保持不变
// （Stable 包的语义变更须走 minor 版本边界 + BREAKING 段，见 api-compat.md）。
func TestClassifyTimeoutProjection(t *testing.T) {
	// 网关超时形态：net.Error 的 Timeout() 语义。
	timeoutNet := &net.OpError{Op: "dial", Err: timeoutError{}}

	tests := []struct {
		outcome Outcome
		err     error
		want    OutcomeClass
		ok      bool
	}{
		// 超时优先于 outcome：applied 也可能是「施加了但响应丢了」
		{OutcomeApplied, context.DeadlineExceeded, ClassUncertain, true},
		{OutcomeContended, context.DeadlineExceeded, ClassUncertain, true},
		{OutcomeUncertain, context.DeadlineExceeded, ClassUncertain, true},
		{OutcomeReplayed, context.DeadlineExceeded, ClassUncertain, true},
		// 包了 deadline 的错误同样算超时
		{OutcomeApplied, fmt.Errorf("施加超时: %w", context.DeadlineExceeded), ClassUncertain, true},
		// os.ErrDeadlineExceeded 与 net.Error 的 Timeout() 形态
		{OutcomeApplied, os.ErrDeadlineExceeded, ClassUncertain, true},
		{OutcomeApplied, timeoutNet, ClassUncertain, true},
		// 非超时错误不受影响（口径不变）
		{OutcomeApplied, nil, ClassApplied, true},
		{OutcomeContended, nil, ClassContendedClean, true},
		{OutcomeContended, errors.New("闸故障"), ClassFailed, true},
		{Outcome(99), nil, 0, false},
	}
	for _, tt := range tests {
		got, ok := ClassifyWith(tt.outcome, tt.err, IsTimeout)
		if got != tt.want || ok != tt.ok {
			t.Errorf("ClassifyWith(%v, %v) = (%v, %v)，want (%v, %v)", tt.outcome, tt.err, got, ok, tt.want, tt.ok)
		}
	}
}

// TestClassifyKeepsStableSemantics #686：Classify 的既有口径**不变**——
// Stable 包的语义变更须走 minor 版本边界 + BREAKING 段，不能在补丁版本里静默改掉。
func TestClassifyKeepsStableSemantics(t *testing.T) {
	got, ok := Classify(OutcomeApplied, context.DeadlineExceeded)
	if got != ClassApplied || !ok {
		t.Fatalf("Classify 的既有口径不得改变，实得 (%v, %v)", got, ok)
	}
	got, ok = Classify(OutcomeContended, errors.New("闸故障"))
	if got != ClassFailed || !ok {
		t.Fatalf("Classify 的既有口径不得改变，实得 (%v, %v)", got, ok)
	}
}

// TestClassifyWithInjectedTimeout #686：宿主的自有超时形态经注入口径同样归入 uncertain。
func TestClassifyWithInjectedTimeout(t *testing.T) {
	own := errors.New("网关 504")
	isTimeout := func(err error) bool { return err != nil && err.Error() == "网关 504" }

	got, ok := ClassifyWith(OutcomeApplied, own, isTimeout)
	if got != ClassUncertain || !ok {
		t.Fatalf("注入超时判定后应归入 uncertain，实得 (%v, %v)", got, ok)
	}
	// 未命中的错误不受影响
	got, ok = ClassifyWith(OutcomeApplied, errors.New("别的错"), isTimeout)
	if got != ClassApplied || !ok {
		t.Fatalf("非超时错误不应被改判，实得 (%v, %v)", got, ok)
	}
	// 判定函数为 nil ⇒ 不启用超时投影（等价于旧行为）
	got, ok = ClassifyWith(OutcomeApplied, own, nil)
	if got != ClassApplied || !ok {
		t.Fatalf("nil 判定函数不应启用超时投影，实得 (%v, %v)", got, ok)
	}
}
