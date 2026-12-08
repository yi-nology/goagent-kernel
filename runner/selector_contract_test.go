// selector_contract_test.go —— 本仓 runner.Select 接入 runnertest 共享契约套件
// （issue #607）：验「套件 ↔ 本包真实 Select 实现」两侧不脱钩。
package runner_test

import (
	"context"
	"testing"

	"github.com/yi-nology/goagent-kernel/runner"
	"github.com/yi-nology/goagent-kernel/runner/runnertest"
)

func TestSelectorContractConformance(t *testing.T) {
	runnertest.Run(t, func(t *testing.T) runnertest.Harness {
		var installed []runner.Descriptor
		return runnertest.Harness{
			Install: func(_ *testing.T, descs []runner.Descriptor) {
				installed = append([]runner.Descriptor(nil), descs...)
			},
			Select: func(_ context.Context, req runner.Requirements) (runner.Descriptor, error) {
				return runner.Select(req, installed, func(d runner.Descriptor) runner.Resources {
					return d.Capacity
				})
			},
		}
	})
}
