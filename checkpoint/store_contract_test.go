package checkpoint

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// store_contract_test.go —— Store 拷贝义务分界的契约边界（issue #554）。
//
// 契约措辞：拷贝义务按「是否持引用」分界——同步消费无需拷贝、保留引用必须
// Clone。本文件把措辞变成可执行事实：三条改写面（Clone 全防）+ 两条边界
// （同步消费免拷贝成立 / 保留引用不拷贝会烂）。

// TestCloneBlocksThreeMutationFaces Clone 全防三改写面（issue #554）：
// 元素改写 / 追加写穿 / map 写穿——缺一即静默别名 bug。
func TestCloneBlocksThreeMutationFaces(t *testing.T) {
	src := Snapshot{
		RunID:  "r1",
		Seq:    1,
		Status: "running",
		Done:   make([]string, 2, 8), // 留空闲位：追加写穿不复制就必现
		Fields: map[string]string{"goal": "g1"},
	}
	src.Done[0], src.Done[1] = "s1", "s2"
	got := src.Clone()

	// ① 元素改写
	src.Done[0] = "MUTATED"
	if got.Done[0] != "s1" {
		t.Fatalf("元素改写写穿了 Clone：%q", got.Done[0])
	}
	// ② 追加写穿（src 有空闲位——共享数组时 append 会写到 Clone 可见的桶里）
	src.Done = append(src.Done, "s3", "s4", "s5", "s6", "s7", "s8")
	if len(got.Done) != 2 {
		t.Fatalf("追加写穿了 Clone：%v", got.Done)
	}
	// 反向也不得穿：Clone 自己追加不影响 src
	got.Done = append(got.Done, "clone-only")
	if len(src.Done) != 8 {
		t.Fatalf("Clone 追加写穿了 src：%v", src.Done)
	}
	// ③ map 写穿
	src.Fields["goal"] = "MUTATED"
	src.Fields["extra"] = "x"
	if got.Fields["goal"] != "g1" {
		t.Fatalf("map 写穿了 Clone：%v", got.Fields)
	}
	if _, ok := got.Fields["extra"]; ok {
		t.Fatalf("map 新增键写穿了 Clone：%v", got.Fields)
	}
}

// syncConsumerStore 同步消费型 store：Save 里立即序列化成文本，不保留任何
// 别名（契约分界的「无需拷贝」一侧）。
type syncConsumerStore struct {
	saved string
}

func (s *syncConsumerStore) Save(_ context.Context, snap Snapshot) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%d|%s|%s", snap.RunID, snap.Seq, snap.Status, strings.Join(snap.Done, ","))
	for k, v := range snap.Fields {
		fmt.Fprintf(&b, "|%s=%s", k, v)
	}
	s.saved = b.String() // 只留序列化产物——快照本体不留引用
	return nil
}

func (s *syncConsumerStore) Load(context.Context, string) (Snapshot, error) {
	return Snapshot{}, ErrNotFound
}

// retentiveStore 保留引用型 store（反证替身）：Save 直接持有切片/map 别名。
type retentiveStore struct{ snap Snapshot }

func (s *retentiveStore) Save(_ context.Context, snap Snapshot) error {
	s.snap = snap // 不拷贝——契约要求保留引用必须 Clone，这里故意违反
	return nil
}

func (s *retentiveStore) Load(context.Context, string) (Snapshot, error) {
	return s.snap, nil
}

// TestSyncConsumerStoreNeedsNoCopy 同步消费免拷贝成立（issue #554）：
// Save 返回后调用方继续改快照，已序列化的落库事实纹丝不动——这就是
// 「同步消费无需拷贝」可依赖的依据。
func TestSyncConsumerStoreNeedsNoCopy(t *testing.T) {
	st := &syncConsumerStore{}
	snap := Snapshot{RunID: "r1", Seq: 1, Done: []string{"s1"}, Fields: map[string]string{"k": "v"}}
	if err := st.Save(context.Background(), snap); err != nil {
		t.Fatal(err)
	}
	want := st.saved
	snap.Done[0] = "MUTATED"
	snap.Fields["k"] = "MUTATED"
	snap.Done = append(snap.Done, "s2")
	if st.saved != want {
		t.Fatalf("同步消费的落库事实被调用方改动波及：%q ≠ %q", st.saved, want)
	}
}

// TestRetentiveStoreWithoutCloneCorrupts 反证（issue #554）：保留引用又不
// Clone ⇒ 落库事实被调用方改动打烂——这就是契约要求「保留引用必须 Clone」
// 的原因（坏实现会烂，不是防御性教条）。
func TestRetentiveStoreWithoutCloneCorrupts(t *testing.T) {
	st := &retentiveStore{}
	snap := Snapshot{RunID: "r1", Seq: 1, Done: []string{"s1"}}
	if err := st.Save(context.Background(), snap); err != nil {
		t.Fatal(err)
	}
	snap.Done[0] = "MUTATED"
	got, err := st.Load(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Done[0] != "MUTATED" {
		t.Fatalf("反证失效：不拷贝却没有写穿（契约前提变了要重审本用例），实得 %v", got.Done)
	}
	// 同一形状接上 Clone 就安全——契约的另一侧
	st2 := &retentiveStore{}
	if err := st2.Save(context.Background(), snap.Clone()); err != nil {
		t.Fatal(err)
	}
	snap.Done[0] = "MUTATED-AGAIN"
	got2, _ := st2.Load(context.Background(), "r1")
	if got2.Done[0] == "MUTATED-AGAIN" {
		t.Fatal("Clone 后仍被写穿——Clone 的深拷贝坏了")
	}
}
