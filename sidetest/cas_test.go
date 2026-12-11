package sidetest_test

import (
	"context"
	"sync"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/checkpoint"
	"github.com/yi-nology/goagent-kernel/sidetest"
)

// memCAS 是一份**按契约实现**的内存 StoreCAS，用来检验 RunCAS 套件本身。
//
// 与 memStore 同一个立论：套件若没有实现跑过，它自己就可能是错的——
// 「套件全绿」和「套件本身写错了」在结果上无法区分。故这里提供一份最小
// 实现：按契约写，跑套件应当全绿；若它红了，那是套件或契约错了。
//
// 这份实现同时是**宿主怎么接 RunCAS** 的活样例：实现 checkpoint.StoreCAS，
// 然后把自己的测试指向 sidetest.RunCAS。
type memCAS struct {
	mu   sync.Mutex
	snap map[string]checkpoint.Snapshot
}

// SaveIfNewer 契约的内存形态：互斥锁下的「已持久化序号严格小于才写」，
// 等价于 SQL 的 UPDATE ... WHERE seq < ?。被拒时用 ErrStaleSeq 包装上下文
// （errors.Is 判定位不丢），写入时 Clone 断开与调用方 map/slice 的别名。
func (m *memCAS) SaveIfNewer(_ context.Context, s checkpoint.Snapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.Seq == 0 {
		// v0.33.0 契约：Seq==0 不是一次真实提交，首写也必须拒——
		// 「无记录视作已持久化序号为 0」的另一面是 0 < 0 不成立。
		return errors.Wrapf(checkpoint.ErrStaleSeq, "Seq==0 不是一次真实提交")
	}
	if cur, ok := m.snap[s.RunID]; ok && cur.Seq >= s.Seq {
		return errors.Wrapf(checkpoint.ErrStaleSeq, "序号回退：已持久化 %d，本次 %d", cur.Seq, s.Seq)
	}
	m.snap[s.RunID] = s.Clone()
	return nil
}

// Load 无记录返回 ErrNotFound（包装保留），不得返回 (零值, nil)。
func (m *memCAS) Load(_ context.Context, runID string) (checkpoint.Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.snap[runID]
	if !ok {
		return checkpoint.Snapshot{}, errors.Wrapf(checkpoint.ErrNotFound, "run %s 无记录", runID)
	}
	return s, nil
}

// TestMemCASSatisfiesKernelContract 用 kernel 的 RunCAS 共享契约套件检验
// memCAS——套件自身正确性的锚（红了 = 套件或契约错，不是这份实现错）。
func TestMemCASSatisfiesKernelContract(t *testing.T) {
	sidetest.RunCAS(t, func(t *testing.T) checkpoint.StoreCAS {
		return &memCAS{snap: map[string]checkpoint.Snapshot{}}
	})
}
