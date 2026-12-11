package sidetest_test

import (
	"testing"

	"github.com/yi-nology/goagent-kernel/eventbus"
	"github.com/yi-nology/goagent-kernel/sidetest"
)

// TestMemoryEventStoreSatisfiesKernelContract 用 kernel 的 RunEventStore 共享
// 契约套件检验 eventbus.MemoryStore——套件自身正确性的锚（红了 = 套件或契约
// 错，不是这份实现错）。这份实现同时是「宿主怎么接 RunEventStore」的活样例。
func TestMemoryEventStoreSatisfiesKernelContract(t *testing.T) {
	sidetest.RunEventStore(t, func(t *testing.T) sidetest.EventStore {
		return eventbus.NewMemoryStore()
	})
}
