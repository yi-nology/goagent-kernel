package eventbus

import (
	"context"
	"testing"
)

// TestMemoryStoreRead #688：读面契约（游标升序 / 分区过滤 / 条数上限 / 水位口径）。
func TestMemoryStoreRead(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	evs := []Event{
		{SessionID: "s1", Tenant: "t1", Type: "a"},
		{SessionID: "s2", Tenant: "t1", Type: "b"},
		{SessionID: "s1", Tenant: "t2", Type: "c"},
		{SessionID: "s1", Tenant: "t1", Type: "d"},
	}
	for _, ev := range evs {
		if _, err := st.Insert(ctx, ev); err != nil {
			t.Fatalf("Insert 失败: %v", err)
		}
	}

	tests := []struct {
		name      string
		q         ReadQuery
		wantTypes []string
		wantWater uint64
	}{
		{"全读", ReadQuery{}, []string{"a", "b", "c", "d"}, 4},
		{"游标之后", ReadQuery{Cursor: 2}, []string{"c", "d"}, 4},
		{"会话过滤", ReadQuery{SessionID: "s1"}, []string{"a", "c", "d"}, 4},
		{"租户过滤", ReadQuery{Tenant: "t1"}, []string{"a", "b", "d"}, 4},
		{"会话+租户过滤", ReadQuery{SessionID: "s1", Tenant: "t1"}, []string{"a", "d"}, 4},
		{"条数上限", ReadQuery{Limit: 2}, []string{"a", "b"}, 2},
		{"过滤后无命中", ReadQuery{SessionID: "s-none"}, nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, water, err := st.Read(ctx, tt.q)
			if err != nil {
				t.Fatalf("Read 失败: %v", err)
			}
			if len(got) != len(tt.wantTypes) {
				t.Fatalf("应返回 %d 条，实得 %d", len(tt.wantTypes), len(got))
			}
			for i, want := range tt.wantTypes {
				if got[i].Type != want {
					t.Errorf("第 %d 条应为 %q，实得 %q", i, want, got[i].Type)
				}
			}
			if water != tt.wantWater {
				t.Errorf("水位应为 %d，实得 %d", tt.wantWater, water)
			}
		})
	}
}

// TestMemoryStoreReadAscending #688：读段 ID 严格递增且互不重复。
func TestMemoryStoreReadAscending(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	for i := 0; i < 5; i++ {
		if _, err := st.Insert(ctx, Event{SessionID: "s1", Type: "x"}); err != nil {
			t.Fatalf("Insert 失败: %v", err)
		}
	}
	got, _, err := st.Read(ctx, ReadQuery{})
	if err != nil {
		t.Fatalf("Read 失败: %v", err)
	}
	for i := 1; i < len(got); i++ {
		if got[i].ID <= got[i-1].ID {
			t.Fatalf("读段 ID 必须严格递增：%d 后是 %d", got[i-1].ID, got[i].ID)
		}
	}
}

// TestMemoryStoreReadIsolatesPayload #688：读出的事件与写入时的载荷不共享底层。
func TestMemoryStoreReadIsolatesPayload(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	payload := map[string]any{"k": "v"}
	if _, err := st.Insert(ctx, Event{SessionID: "s1", Payload: payload}); err != nil {
		t.Fatalf("Insert 失败: %v", err)
	}
	payload["k"] = "改写"
	got, _, err := st.Read(ctx, ReadQuery{})
	if err != nil {
		t.Fatalf("Read 失败: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("应读到 1 条，实得 %d", len(got))
	}
	if got[0].Payload["k"] != "v" {
		t.Fatalf("读出的载荷被写入方的改写穿帮：%v", got[0].Payload)
	}
	got[0].Payload["k"] = "再改"
	again, _, err := st.Read(ctx, ReadQuery{})
	if err != nil {
		t.Fatalf("Read 失败: %v", err)
	}
	if again[0].Payload["k"] != "v" {
		t.Fatalf("读出的载荷被读方的改写穿帮：%v", again[0].Payload)
	}
}
