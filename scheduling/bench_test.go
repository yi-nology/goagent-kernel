// bench_test.go —— scheduling 的性能基线（issue #634）。
//
// QuotaStore / FairPicker 判据面齐全但此前零基准：存储交互成本、Pick 成本
// 随参与者数的增长曲线没有数字，超卖与饿死边界没有量纲参照。基线量两组：
//
//   - FairPicker：10 / 100 / 1000 参与者（权重全 1），每轮 Pick+Record——
//     Pick 是「最欠者优先」的线性扫描，成本随参与者数**线性增长**是已知
//     形态，基线把它变成可对账的数字；
//   - MemQuotaStore：并发 Reserve/Release 竞争（RunParallel）——量的是
//     参考实现「单锁账本」的竞争成本。它是单进程测试替身（跨进程原子性
//     由宿主存储负责），基线量的是本包判据链的账本成本，不是真实共享
//     存储的 IO。
//
// 基线不是门槛（口径见 docs/BENCH-BASELINE-20261113.md）：allocs/op 是判据、
// ns/op 是参照。
package scheduling

import (
	"context"
	"strconv"
	"testing"
)

// BenchmarkFairPicker 公平选择器的 Pick+Record 成本曲线（参与者数 ×3 档）。
func BenchmarkFairPicker(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		b.Run("participants="+strconv.Itoa(n), func(b *testing.B) {
			weights := make(map[string]int, n)
			for i := range n {
				weights["p-"+strconv.Itoa(i)] = 1
			}
			p, err := NewFairPicker(weights)
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				p.Record(p.Pick())
			}
		})
	}
}

// BenchmarkQuotaStoreReserveRelease 内存账本的并发预留+归还竞争
// （预占与归还立即成对，稳态在途恒 ≤ 工作线程数；上限给足，不触发 ErrQuotaExhausted）。
func BenchmarkQuotaStoreReserveRelease(b *testing.B) {
	ctx := context.Background()
	store, err := NewMemQuotaStore(map[string]int64{"bench": 1 << 40})
	if err != nil {
		b.Fatal(err)
	}
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			lease, err := store.ReserveLease(ctx, QuotaRequest{Resource: "bench", Amount: 1, Owner: "bench"})
			if err != nil {
				b.Fatal(err)
			}
			if err := store.Release(ctx, lease); err != nil {
				b.Fatal(err)
			}
		}
	})
}
