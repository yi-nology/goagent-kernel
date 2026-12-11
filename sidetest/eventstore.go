// eventstore.go —— 事件存储（写面 + 读面）的**共享契约测试套件**（issue #688）。
//
// 与 cas.go 同一范式：宿主实现事件存储后，把本套件接进自己的测试里跑一遍，
// 违反哪条契约就红在哪一条。硬失败，不静默跳过（理由见 sidetest.go 包注释
// 「为什么是硬失败」）。
//
// # 为什么单独一个入口
//
// sideeffect 的 Run 判的是「副作用闸」语义、RunCAS 判的是「进度快照 CAS」
// 语义；本套件判的是**事件存储的读面**（查询/重放那一族）——三者契约面不同，
// 强拉成同一个 Factory 会逼事件存储实现陪跑无关接口。
//
// # 覆盖了什么（每条子测试对应一个真实失效形态）
//
//  1. ordered_unique        返回段按 ID 升序且互异（游标推进的前提）
//  2. after_cursor         游标下界生效：只取 ID > After
//  3. tenant_isolation     租户隔离 fail-closed：绝不返回别租户的事件
//  4. session_filter       会话维度过滤
//  5. limit_applied        上限截断只截事件
//  6. watermark_unaffected 水位线不受 After/Limit 影响（维度内最大游标）
//
// 其中 6 最容易实现歪：水位线答的是「这一维度现在到哪儿了」，不是「这次取到
// 了哪儿」——两者混同会让接管方以为自己追平了，实际还差着一段。
package sidetest

import (
	"context"
	"testing"

	"github.com/yi-nology/goagent-kernel/eventbus"
)

// EventStore 事件存储的被测面：写面（eventbus.Store）+ 读面（eventbus.Reader）。
//
// 读面是**可选**契约面（宿主可以只实现写面），但一旦实现就必须满足
// eventbus.Reader 的六条契约——本套件判的就是这些。
type EventStore interface {
	eventbus.Store
	eventbus.Reader
}

// EventStoreFactory 构造被测事件存储实现。每个子测试调用一次，构造一份全新
// 实现（子测试之间不得共享状态）。
type EventStoreFactory func(t *testing.T) EventStore

// RunEventStore 跑事件存储（写面 + 读面）完整契约场景（6 个子测试）。
//
// 接入方式与 RunCAS 同型：宿主在自己的 _test.go 里构造实现并调用本套件。
func RunEventStore(t *testing.T, factory EventStoreFactory) {
	t.Helper()

	t.Run("ordered_unique", func(t *testing.T) { esOrderedUnique(t, factory) })
	t.Run("after_cursor", func(t *testing.T) { esAfterCursor(t, factory) })
	t.Run("tenant_isolation", func(t *testing.T) { esTenantIsolation(t, factory) })
	t.Run("session_filter", func(t *testing.T) { esSessionFilter(t, factory) })
	t.Run("limit_applied", func(t *testing.T) { esLimitApplied(t, factory) })
	t.Run("watermark_unaffected", func(t *testing.T) { esWatermarkUnaffected(t, factory) })
}

// esSeed 写入四条跨两个租户、三个会话的事件，返回按插入序的游标。
func esSeed(t *testing.T, st EventStore) []uint64 {
	t.Helper()
	ctx := context.Background()
	ids := make([]uint64, 0, 4)
	for _, ev := range []eventbus.Event{
		{SessionID: "s1", Tenant: "t1", Type: eventbus.EventStepStarted},
		{SessionID: "s1", Tenant: "t1", Type: eventbus.EventStepFinished},
		{SessionID: "s2", Tenant: "t1", Type: eventbus.EventStepStarted},
		{SessionID: "s1", Tenant: "t2", Type: eventbus.EventStepStarted},
	} {
		id, err := st.Insert(ctx, ev)
		if err != nil {
			t.Fatalf("Insert: %v", err)
		}
		ids = append(ids, id)
	}
	return ids
}

// esOrderedUnique 返回段必须按 ID 升序且互异——游标推进建立在这个序上。
func esOrderedUnique(t *testing.T, factory EventStoreFactory) {
	t.Helper()
	st := factory(t)
	ids := esSeed(t, st)

	got, wm, err := st.Read(context.Background(), eventbus.ReadQuery{})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != len(ids) {
		t.Fatalf("全量读回应得 %d 条, got %d", len(ids), len(got))
	}
	for i, ev := range got {
		if ev.ID != ids[i] {
			t.Fatalf("第 %d 条游标应为 %d, got %d", i, ids[i], ev.ID)
		}
		if i > 0 && ev.ID <= got[i-1].ID {
			t.Fatalf("返回段必须严格递增, got %d 前一条 %d", ev.ID, got[i-1].ID)
		}
	}
	if wm != ids[len(ids)-1] {
		t.Fatalf("水位线应为维度内最大游标 %d, got %d", ids[len(ids)-1], wm)
	}
}

// esAfterCursor 游标下界生效：只取 ID > After。
func esAfterCursor(t *testing.T, factory EventStoreFactory) {
	t.Helper()
	st := factory(t)
	ids := esSeed(t, st)

	got, _, err := st.Read(context.Background(), eventbus.ReadQuery{After: ids[1]})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 2 || got[0].ID != ids[2] || got[1].ID != ids[3] {
		t.Fatalf("After 之后应得 %d、%d, got %d 条", ids[2], ids[3], len(got))
	}
}

// esTenantIsolation 租户隔离 fail-closed：绝不返回别租户的事件。
func esTenantIsolation(t *testing.T, factory EventStoreFactory) {
	t.Helper()
	st := factory(t)
	ids := esSeed(t, st)

	got, wm, err := st.Read(context.Background(), eventbus.ReadQuery{Tenant: "t2"})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 1 || got[0].ID != ids[3] {
		t.Fatalf("租户过滤应只得 %d 一条, got %d 条", ids[3], len(got))
	}
	for _, ev := range got {
		if ev.Tenant != "t2" {
			t.Fatalf("租户隔离被破: 返回了租户 %q 的事件", ev.Tenant)
		}
	}
	if wm != ids[3] {
		t.Fatalf("租户维度水位线应为 %d, got %d", ids[3], wm)
	}
}

// esSessionFilter 会话维度过滤。
func esSessionFilter(t *testing.T, factory EventStoreFactory) {
	t.Helper()
	st := factory(t)
	ids := esSeed(t, st)

	got, wm, err := st.Read(context.Background(),
		eventbus.ReadQuery{Tenant: "t1", SessionID: "s1"})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 2 || got[0].ID != ids[0] || got[1].ID != ids[1] {
		t.Fatalf("会话过滤应得 %d、%d, got %d 条", ids[0], ids[1], len(got))
	}
	if wm != ids[1] {
		t.Fatalf("会话维度水位线应为 %d, got %d", ids[1], wm)
	}
}

// esLimitApplied 上限截断只截事件。
func esLimitApplied(t *testing.T, factory EventStoreFactory) {
	t.Helper()
	st := factory(t)
	ids := esSeed(t, st)

	got, _, err := st.Read(context.Background(), eventbus.ReadQuery{Limit: 2})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 2 || got[0].ID != ids[0] || got[1].ID != ids[1] {
		t.Fatalf("Limit=2 应得前两条, got %d 条", len(got))
	}
}

// esWatermarkUnaffected 水位线不受 After/Limit 影响——它答的是「这一维度现在
// 到哪儿了」，不是「这次取到了哪儿」。
func esWatermarkUnaffected(t *testing.T, factory EventStoreFactory) {
	t.Helper()
	st := factory(t)
	ids := esSeed(t, st)

	_, wmLimit, err := st.Read(context.Background(), eventbus.ReadQuery{Limit: 1})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if wmLimit != ids[3] {
		t.Fatalf("水位线不受 Limit 影响，应为 %d, got %d", ids[3], wmLimit)
	}
	_, wmAfter, err := st.Read(context.Background(), eventbus.ReadQuery{After: ids[3]})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if wmAfter != ids[3] {
		t.Fatalf("水位线不受 After 影响，应为 %d, got %d", ids[3], wmAfter)
	}
}
