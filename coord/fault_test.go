// fault_test.go —— 协调后端的存储故障注入。
//
// 两类故障：① 键下内容被旁路写坏（不是本适配器的编码）；② 后端 Txn 自身
// 故障（基础设施错误，不是「这次没轮上」）。两者的正确形态都是**显式失败**，
// 不得被静默吞成零值 / 输家。
package coord

import (
	"context"
	"testing"

	"github.com/oekit/pkg/errors"
)

// TestFaultMalformedRecordIsRejected 故障注入：任务键下是一段无法解码的
// 字节（存储被旁路写坏 / 别人写的键 / 版本错配）。
//
// 期望失败形态（坏实现必红）：
//   - 把坏记录解成零值任务 ⇒ List 返回一条「看起来合法」的脏数据；
//   - 静默跳过坏记录 ⇒ 任务凭空消失，宿主以为板上没有它。
//
// 正确形态：显式报 ErrMalformedRecord 并返回 nil 结果。
func TestFaultMalformedRecordIsRejected(t *testing.T) {
	ctx := context.Background()
	be := NewMemoryBackend()
	a, err := NewBoardAdapter(be)
	if err != nil {
		t.Fatal(err)
	}

	// 旁路写入坏记录（模拟存储损坏 / 非本适配器的写入方）。
	if _, err := be.Txn(ctx, nil, []Mutation{{Key: taskKey("", "bad"), Val: []byte("{not-json")}}); err != nil {
		t.Fatalf("注入坏记录: %v", err)
	}

	list, err := a.List(ctx)
	if !errors.Is(err, ErrMalformedRecord) {
		t.Fatalf("坏记录必须报 ErrMalformedRecord，实得 %v", err)
	}
	if list != nil {
		t.Fatalf("报错时不得返回部分结果，实得 %+v", list)
	}
}

// TestFaultConcurrentTxnInfraErrorIsNotLoser 故障注入：后端 Txn 返回基础
// 设施错误（不是 applied=false 的争用结论）。
//
// 期望失败形态（坏实现必红）：把 error 当输家 ⇒ 判据可能以「0 个赢家」
// 或干脆「全输」收场，结论不指向真因（后端坏了）；更坏的是把 error 当
// 成功，判据直接变绿。
//
// 正确形态：error 原样进结论（errors.Is 到注入错误）。
func TestFaultConcurrentTxnInfraErrorIsNotLoser(t *testing.T) {
	boom := errors.New("注入：Txn 基础设施故障")
	b := &failingTxnBackend{inner: NewMemoryBackend(), err: boom}

	err := ConcurrentTxn(context.Background(), b, "k", 2)
	if !errors.Is(err, boom) {
		t.Fatalf("Txn 故障必须原样进结论（errors.Is 到注入错误），实得 %v", err)
	}
}

// failingTxnBackend 只坏 Txn，其余原语透传给内存后端。
type failingTxnBackend struct {
	inner *MemoryBackend
	err   error
}

func (b *failingTxnBackend) Snapshot(ctx context.Context, keys ...string) (map[string]Entry, error) {
	return b.inner.Snapshot(ctx, keys...)
}

func (b *failingTxnBackend) Txn(context.Context, []Assert, []Mutation) (bool, error) {
	return false, b.err
}

func (b *failingTxnBackend) Keys(ctx context.Context, prefix string) ([]string, error) {
	return b.inner.Keys(ctx, prefix)
}

func (b *failingTxnBackend) ScanSnapshot(ctx context.Context, prefix string) (map[string]Entry, error) {
	return b.inner.ScanSnapshot(ctx, prefix)
}
