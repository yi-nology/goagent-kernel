package delegatetest

import (
	"testing"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// TestFakeSinkContract 套件在内存替身上必须全绿（判据自身没坏）。
func TestFakeSinkContract(t *testing.T) {
	RunSink(t, func(t *testing.T) delegate.Sink { return NewFakeSink() })
}

// TestResumableHarnessContract 可恢复 Fake 必须满足 Harness 契约。
func TestResumableHarnessContract(t *testing.T) {
	RunHarness(t, func(t *testing.T) Harness {
		return NewResumableHarness(Script{Outcomes: []delegate.Result{completedResult("完成")}})
	})
}

// TestNonResumableHarnessContract 不可恢复 Fake 必须满足 Harness 契约
// （Resume 显式 Unsupported 也是合法声明）。
func TestNonResumableHarnessContract(t *testing.T) {
	RunHarness(t, func(t *testing.T) Harness {
		return NewNonResumableHarness(Script{Outcomes: []delegate.Result{completedResult("完成")}})
	})
}

// TestNoUsageHarnessContract 声明不回报用量的 Fake 也必须过套件。
func TestNoUsageHarnessContract(t *testing.T) {
	caps := defaultCapabilities(delegate.ResumeSupported)
	caps.UsageReporting = false
	RunHarness(t, func(t *testing.T) Harness {
		return NewFakeHarness(caps, Script{Outcomes: []delegate.Result{completedResult("完成")}})
	})
}
