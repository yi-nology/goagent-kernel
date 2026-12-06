package runnertest_test

import (
	"context"
	"testing"

	"github.com/yi-nology/goagent-kernel/runner"
	"github.com/yi-nology/goagent-kernel/runner/runnertest"
)

// memSelector 套件自身的参考测试替身（只用于验证套件可跑通，不是宿主可用的实现）。
type memSelector struct {
	descs []runner.Descriptor
}

func (m *memSelector) install(_ *testing.T, descs []runner.Descriptor) {
	m.descs = append([]runner.Descriptor(nil), descs...)
}

func (m *memSelector) selectOne(ctx context.Context, req runner.Requirements) (runner.Descriptor, error) {
	return runner.Select(req, m.descs, func(d runner.Descriptor) runner.Resources { return d.Capacity })
}

func TestSuiteHasTeeth(t *testing.T) {
	runnertest.Run(t, func(t *testing.T) runnertest.Harness {
		m := &memSelector{}
		return runnertest.Harness{
			Install: m.install,
			Select:  m.selectOne,
		}
	})
}
