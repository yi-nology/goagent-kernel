package delegatetest

import (
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// TestScenarioMatrix ADR-0012 的 15 场景矩阵：每一行都有一条可复跑的判据。
//
// 行号与 ADR 的矩阵一致；改动场景时两边一起改——只改一边，下一个读者
// 会以为覆盖还在。行 1–4、5、6、15 走 delegate.Executor 套件；
// 行 7、9–14 走 delegate.Sink 终态接纳面套件。
func TestScenarioMatrix(t *testing.T) {
	resumable := NewReferenceFactory(true)
	oneShot := NewReferenceFactory(false)
	sink := func(t *testing.T) delegate.Sink { return NewFakeSink() }

	cases := []struct {
		name string
		run  func(t *testing.T) error
	}{
		{"01_normal_complete", func(t *testing.T) error {
			return checkNormalCompletion(resumable(ScenarioCompleted))
		}},
		{"02_partial_complete", func(t *testing.T) error {
			return checkPartialCompletion(resumable(ScenarioPartial))
		}},
		{"03_failed", func(t *testing.T) error {
			return checkFailedResult(resumable(ScenarioFailed))
		}},
		{"04_timeout", func(t *testing.T) error {
			return checkTimeoutResult(resumable(ScenarioTimeout))
		}},
		{"05_cancel_vs_complete", func(t *testing.T) error {
			return checkCancelVsComplete(sink(t))
		}},
		{"06_rejected", func(t *testing.T) error {
			return checkRefusalIsNotFailure(resumable(ScenarioRefused))
		}},
		{"07_unsupported", func(t *testing.T) error {
			return checkUnsupportedNeverRuns(resumable(ScenarioUnsupported))
		}},
		{"08_resume_unsupported", func(t *testing.T) error {
			if err := checkResumeDeclaration(oneShot(ScenarioCompleted)); err != nil {
				return err
			}
			if err := delegate.ResumeUnsupported.CheckResume(); !errors.Is(err, delegate.ErrResumeUnsupported) {
				return errors.New("不支持续跑时必须返回 ErrResumeUnsupported")
			}
			return nil
		}},
		{"09_duplicate_events", func(t *testing.T) error {
			return checkTerminalSealed(sink(t))
		}},
		{"10_executor_death_takeover", func(t *testing.T) error {
			return checkStaleAttempt(sink(t))
		}},
		{"11_stale_result", func(t *testing.T) error {
			return checkStaleAttempt(sink(t))
		}},
		{"12_uncertain", func(t *testing.T) error {
			if err := checkUncertainBlocksTerminal(sink(t)); err != nil {
				return err
			}
			return checkRetryBeforeReconcile(sink(t))
		}},
		{"13_reconcile_hit", func(t *testing.T) error {
			return checkReconcileHit(sink(t))
		}},
		{"14_reconcile_miss", func(t *testing.T) error {
			return checkReconcileMiss(sink(t))
		}},
		{"15_no_usage_report", func(t *testing.T) error {
			return checkUsageNotFaked(resumable(ScenarioNoUsage))
		}},
	}
	if len(cases) != 15 {
		t.Fatalf("场景矩阵应为 15 行，实得 %d", len(cases))
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.run(t); err != nil {
				t.Fatal(err)
			}
		})
	}
}
