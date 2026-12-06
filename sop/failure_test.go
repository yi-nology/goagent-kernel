package sop

import (
	"strings"
	"testing"
)

func TestFailureActionVocab(t *testing.T) {
	all := AllFailureActions()
	if len(all) != 4 {
		t.Fatalf("处置动作应为 4 种，实际 %d", len(all))
	}
	for _, a := range all {
		if !a.Valid() {
			t.Fatalf("枚举里的 %q 未通过 Valid", a)
		}
	}
	if FailureAction("").Valid() || FailureAction("panic").Valid() {
		t.Fatalf("词表外动作被判合法")
	}
}

func TestDecideFailure(t *testing.T) {
	cases := []struct {
		name     string
		step     Step
		attempts int
		want     FailureAction
		wantErr  string
	}{
		{name: "零值默认 abort", step: baseStep("a", KindScript), attempts: 1, want: ActionAbort},
		{name: "显式 abort", step: Step{ID: "a", Kind: KindScript, FailurePolicy: FailAbort}, attempts: 1, want: ActionAbort},
		{name: "skip", step: Step{ID: "a", Kind: KindScript, FailurePolicy: FailSkip}, attempts: 1, want: ActionSkip},
		{name: "compensate", step: Step{ID: "a", Kind: KindScript, FailurePolicy: FailCompensate}, attempts: 1, want: ActionCompensate},
		{name: "retry 还有额度", step: Step{ID: "a", Kind: KindScript, FailurePolicy: FailRetry, MaxAttempts: 3}, attempts: 1, want: ActionRetry},
		{name: "retry 额度用尽", step: Step{ID: "a", Kind: KindScript, FailurePolicy: FailRetry, MaxAttempts: 3}, attempts: 3, want: ActionAbort},
		{name: "retry 缺额度声明", step: Step{ID: "a", Kind: KindScript, FailurePolicy: FailRetry}, attempts: 1, wantErr: "没有第二次尝试"},
		{name: "尝试次数为零", step: baseStep("a", KindScript), attempts: 0, wantErr: "attemptsUsed"},
		{name: "未知策略", step: Step{ID: "a", Kind: KindScript, FailurePolicy: "panic"}, attempts: 1, wantErr: "不在词表内"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecideFailure(tc.step, tc.attempts)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("期望错误含 %q，实际 %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("裁决失败: %v", err)
			}
			if got.Action != tc.want {
				t.Fatalf("动作不对: got %s want %s", got.Action, tc.want)
			}
			if got.Reason == "" {
				t.Fatalf("裁决原因不能为空（要进报告）")
			}
		})
	}
}

func TestDecideFailureRetryBoundary(t *testing.T) {
	step := Step{ID: "a", Kind: KindScript, FailurePolicy: FailRetry, MaxAttempts: 2}
	if got, _ := DecideFailure(step, 1); got.Action != ActionRetry {
		t.Fatalf("第 1 次失败应重试: %s", got.Action)
	}
	if got, _ := DecideFailure(step, 2); got.Action != ActionAbort {
		t.Fatalf("第 2 次失败应收敛为 abort: %s", got.Action)
	}
}
