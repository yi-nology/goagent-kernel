package sideeffect

import (
	"context"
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

// TestClassifyTimeout Uncertain 第四形态（#686）：err 含 deadline/timeout
// 时归 ClassUncertain（施加与否不可知），不看 outcome。
func TestClassifyTimeout(t *testing.T) {
	// 措辞冻结：超时判定的默认口径是 context.DeadlineExceeded（可注入扩展）。
	tests := []struct {
		name    string
		outcome Outcome
		err     error
		want    OutcomeClass
		ok      bool
	}{
		{"deadline 优先于零值 outcome（=Applied）", Outcome(0), context.DeadlineExceeded, ClassUncertain, true},
		{"deadline 包装链", Outcome(0), errors.Wrap(context.DeadlineExceeded, "pg: query timed out"), ClassUncertain, true},
		{"contended+deadline 仍归 uncertain", OutcomeContended, context.DeadlineExceeded, ClassUncertain, true},
		{"contended+非超时仍是 failed", OutcomeContended, errors.New("gate down"), ClassFailed, true},
		{"已知 applied 不受超时污染", OutcomeApplied, nil, ClassApplied, true},
		{"非超时 error 走原路径", Outcome(99), errors.New("boom"), 0, false},
	}
	for _, tt := range tests {
		got, ok := Classify(tt.outcome, tt.err)
		if got != tt.want || ok != tt.ok {
			t.Errorf("%s: Classify(%d, %v) = (%d, %v)，want (%d, %v)",
				tt.name, tt.outcome, tt.err, got, ok, tt.want, tt.ok)
		}
	}
}

// TestTimeoutDetectorInjectable 自定义超时判定可注入（网关 504 / 自研哨兵），
// 默认 DeadlineExceeded 口径不被悄悄改掉——注入方应或上默认。
func TestTimeoutDetectorInjectable(t *testing.T) {
	orig := TimeoutDetector
	defer func() { TimeoutDetector = orig }()

	custom := errors.New("gateway timeout 504")
	TimeoutDetector = func(err error) bool {
		return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, custom)
	}
	got, ok := Classify(Outcome(0), errors.Wrap(custom, "upstream"))
	if !ok || got != ClassUncertain {
		t.Fatalf("注入的自定义超时形态应归 uncertain: (%d, %v)", got, ok)
	}
}
