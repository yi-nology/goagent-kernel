package sideeffect

import (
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
