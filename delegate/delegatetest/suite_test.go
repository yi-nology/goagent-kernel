package delegatetest

import (
	"testing"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// TestFakeSinkContract 终态接纳面套件在内存替身上必须全绿（判据自身没坏）。
func TestFakeSinkContract(t *testing.T) {
	RunSink(t, func(t *testing.T) delegate.Sink { return NewFakeSink() })
}

// TestReferenceExtendedScenarios 参考执行体覆盖 Run 新增的部分完成 / 超时 /
// 无用量三个场景（正常完成 / 拒绝 / 能力缺失 / 续跑声明由原有用例覆盖）。
func TestReferenceExtendedScenarios(t *testing.T) {
	factory := NewReferenceFactory(true)
	t.Run("partial_completion", func(t *testing.T) {
		if err := checkPartialCompletion(factory(ScenarioPartial)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("timeout_result", func(t *testing.T) {
		if err := checkTimeoutResult(factory(ScenarioTimeout)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("usage_not_faked", func(t *testing.T) {
		if err := checkUsageNotFaked(factory(ScenarioNoUsage)); err != nil {
			t.Fatal(err)
		}
	})
}
