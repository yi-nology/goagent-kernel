// observe_test.go —— 观测契约套件的参考生产自测：判定函数本体作为生产者
// 必须全绿（套件 ↔ 判定面同源；若两者漂移，这里第一个红）。
package runnertest

import (
	"testing"

	"github.com/yi-nology/goagent-kernel/runner"
)

func TestRunObservationReferenceProducerPasses(t *testing.T) {
	RunObservation(t, func(t *testing.T) ObservationProducer {
		return ObservationProducer{
			HeartbeatProbes: runner.JudgeHeartbeatProbes,
			HeartbeatLease:  runner.JudgeHeartbeatLease,
			Effects:         runner.JudgeEffects,
		}
	})
}
