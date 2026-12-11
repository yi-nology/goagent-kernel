package sideeffect

import (
	"context"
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

// timeoutError 宿主自有的超时错误（**不是**标准库那几种形态，也不实现
// net.Error）——用来验注入口：默认口径读不懂它，只有宿主自己认得。
type timeoutError struct{ msg string }

func (e *timeoutError) Error() string { return e.msg }

// netTimeoutError 实现 net.Error 的超时形态（走 net.Error.Timeout 判定）。
type netTimeoutError struct{}

func (e *netTimeoutError) Error() string   { return "net: 超时" }
func (e *netTimeoutError) Timeout() bool   { return true }
func (e *netTimeoutError) Temporary() bool { return true }

var _ net.Error = (*netTimeoutError)(nil)

// TestIsTimeout #686：超时判据只有一份（标准库三种形态 + 错误链包装）。
func TestIsTimeout(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"普通错误", errors.New("闸不可用"), false},
		{"截止超时", context.DeadlineExceeded, true},
		{"截止超时的包装", errors.Wrap(context.DeadlineExceeded, "取闸超时"), true},
		{"os 截止超时", os.ErrDeadlineExceeded, true},
		{"net 超时", &netTimeoutError{}, true},
	}
	for _, tt := range tests {
		if got := IsTimeout(tt.err); got != tt.want {
			t.Errorf("IsTimeout(%s) = %v，want %v", tt.name, got, tt.want)
		}
	}
}

// TestClassifyTimeoutUncertain #686：超时 ⇒ uncertain 类结论（施加与否不可知）。
//
// 失效形态：超时错误此前在 outcome=applied 时被归成 ClassApplied
// （「已施加」）——那正是重复施加的入口；host 侧的「超时 ⇒ 按未施加重试」
// 保守假设同样会把「其实已施加」重做一遍。
func TestClassifyTimeoutUncertain(t *testing.T) {
	timeoutErrs := []error{
		context.DeadlineExceeded,
		errors.Wrap(context.DeadlineExceeded, "施加超时"),
		os.ErrDeadlineExceeded,
		&netTimeoutError{},
	}
	for _, outcome := range []Outcome{OutcomeApplied, OutcomeReplayed, OutcomeUncertain, OutcomeContended} {
		for _, err := range timeoutErrs {
			got, ok := Classify(outcome, err)
			if got != ClassUncertain || !ok {
				t.Errorf("Classify(%d, %v) = (%d, %v)，want (ClassUncertain, true)", outcome, err, got, ok)
			}
		}
	}
}

// TestClassifyNonTimeoutUnchanged #686：非超时错误的结论逐字不变。
func TestClassifyNonTimeoutUnchanged(t *testing.T) {
	gateErr := errors.New("闸不可用")
	got, ok := Classify(OutcomeContended, gateErr)
	if got != ClassFailed || !ok {
		t.Fatalf("非超时错误不得被改判：got (%d, %v)", got, ok)
	}
	got, ok = Classify(OutcomeApplied, nil)
	if got != ClassApplied || !ok {
		t.Fatalf("Classify(applied, nil) = (%d, %v)，want (ClassApplied, true)", got, ok)
	}
}

// TestClassifyWithTimeoutPredicate #686：宿主自有超时类型经注入口接进同一张分类面。
func TestClassifyWithTimeoutPredicate(t *testing.T) {
	custom := &timeoutError{msg: "远端 504"}

	// 默认口径读不懂它 ⇒ 不按超时处置。
	got, ok := Classify(OutcomeApplied, custom)
	if got != ClassApplied || !ok {
		t.Fatalf("默认口径下自定义错误不应被判超时：got (%d, %v)", got, ok)
	}

	// 注入口命中 ⇒ 与标准库超时同结论。
	got, ok = ClassifyWith(OutcomeApplied, custom, WithTimeoutPredicate(func(err error) bool {
		var te *timeoutError
		return errors.As(err, &te)
	}))
	if got != ClassUncertain || !ok {
		t.Fatalf("注入超时谓词后应判 uncertain：got (%d, %v)", got, ok)
	}
}
