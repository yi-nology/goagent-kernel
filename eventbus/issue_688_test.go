package eventbus

import (
	"context"
	"testing"
)

// #688：事件读面（可选 Reader）的契约——升序、游标下界、租户隔离、维度过滤、
// 上限截断与水位线口径。
//
// 水位线口径是本单最容易实现歪的一处：它答的是「这一维度现在到哪儿了」，
// 不是「这次取到了哪儿」——After/Limit 都不该影响它。

func seedReaderStore(t *testing.T) (*MemoryStore, []uint64) {
	t.Helper()
	ctx := context.Background()
	s := NewMemoryStore()
	ids := make([]uint64, 0, 4)
	for _, ev := range []Event{
		{SessionID: "s1", Tenant: "t1", Type: EventStepStarted},
		{SessionID: "s1", Tenant: "t1", Type: EventStepFinished},
		{SessionID: "s2", Tenant: "t1", Type: EventStepStarted},
		{SessionID: "s1", Tenant: "t2", Type: EventStepStarted},
	} {
		id, err := s.Insert(ctx, ev)
		if err != nil {
			t.Fatalf("Insert: %v", err)
		}
		ids = append(ids, id)
	}
	return s, ids
}

// TestReaderReturnsOrderedUnique 全量读回：ID 升序且互异，水位线 = 最大游标。
func TestReaderReturnsOrderedUnique(t *testing.T) {
	ctx := context.Background()
	s, ids := seedReaderStore(t)

	got, wm, err := s.Read(ctx, ReadQuery{})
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
			t.Fatalf("返回段必须严格递增: %v", ids)
		}
	}
	if wm != ids[len(ids)-1] {
		t.Fatalf("水位线应为最大游标 %d, got %d", ids[len(ids)-1], wm)
	}
}

// TestReaderAfterCursor 游标下界：只取 ID > After 的事件。
func TestReaderAfterCursor(t *testing.T) {
	ctx := context.Background()
	s, ids := seedReaderStore(t)

	got, wm, err := s.Read(ctx, ReadQuery{After: ids[1]})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 2 || got[0].ID != ids[2] || got[1].ID != ids[3] {
		t.Fatalf("After 之后应得 %d、%d, got %v", ids[2], ids[3], ids)
	}
	if wm != ids[3] {
		t.Fatalf("水位线不受 After 影响，应为 %d, got %d", ids[3], wm)
	}
}

// TestReaderLimitDoesNotMoveWatermark 上限截断只截事件，不动水位线。
func TestReaderLimitDoesNotMoveWatermark(t *testing.T) {
	ctx := context.Background()
	s, ids := seedReaderStore(t)

	got, wm, err := s.Read(ctx, ReadQuery{Limit: 2})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 2 || got[0].ID != ids[0] || got[1].ID != ids[1] {
		t.Fatalf("Limit=2 应得前两条, got %v", ids)
	}
	if wm != ids[3] {
		t.Fatalf("水位线不受 Limit 影响，应为 %d, got %d", ids[3], wm)
	}
}

// TestReaderTenantIsolation 租户隔离：Tenant 非空时绝不返回别租户的事件。
func TestReaderTenantIsolation(t *testing.T) {
	ctx := context.Background()
	s, ids := seedReaderStore(t)

	got, wm, err := s.Read(ctx, ReadQuery{Tenant: "t2"})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 1 || got[0].ID != ids[3] || got[0].Tenant != "t2" {
		t.Fatalf("租户过滤应只得 t2 的那一条, got %+v", got)
	}
	if wm != ids[3] {
		t.Fatalf("租户维度水位线应为 %d, got %d", ids[3], wm)
	}
}

// TestReaderSessionFilter 会话过滤：同一租户内按会话取段。
func TestReaderSessionFilter(t *testing.T) {
	ctx := context.Background()
	s, ids := seedReaderStore(t)

	got, wm, err := s.Read(ctx, ReadQuery{Tenant: "t1", SessionID: "s1"})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 2 || got[0].ID != ids[0] || got[1].ID != ids[1] {
		t.Fatalf("会话过滤应得 %d、%d, got %v", ids[0], ids[1], ids)
	}
	if wm != ids[1] {
		t.Fatalf("会话维度水位线应为 %d, got %d", ids[1], wm)
	}
}

// TestReaderEmptyDimension 空维度 ⇒ 空段 + 水位线 0。
func TestReaderEmptyDimension(t *testing.T) {
	ctx := context.Background()
	s, _ := seedReaderStore(t)

	got, wm, err := s.Read(ctx, ReadQuery{Tenant: "t9"})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("无命中的维度应得空段, got %d 条", len(got))
	}
	if wm != 0 {
		t.Fatalf("无命中的维度水位线应为 0, got %d", wm)
	}
}
