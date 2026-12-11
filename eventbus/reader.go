// reader.go —— 事件读面（可选接缝，issue #688）。
//
// # 为什么补读面
//
// 跨副本接管重放是 eventbus 的核心消费场景（AGENTS 前提：「跨副本接管重跑要靠
// 业务幂等键……事件流是接管的对账单」），但存储契约（Store）**只有写面**：
// 按会话取区间、按游标分页、水位线这些判据全在宿主实现里各写一套——写面
// 契约已立，读面缺位是对称缺口。
//
// # 为什么是「可选接口」而不是给 Store 加方法
//
// Store 是 Stable 契约面、宿主实现方遍全网——给接口加方法等于逼所有实现方
// 改代码（breaking）。读面用**可选接口**挂：宿主实现了 Reader 就多一条读法，
// 没实现也不影响既有写面一字不变。
//
// # 与 TailStore 的分工（两者不互相替代）
//
// TailStore 是**尾随补灌**的读面（ListAfter 必须无空洞推进——那是 Tailer 游标
// 单调性的前提）；Reader 是**查询/重放**的读面（按会话/租户取一段历史）。
// 同一存储可以同时实现两者。
package eventbus

import "context"

// ReadQuery 读面查询条件（issue #688）。
type ReadQuery struct {
	// Tenant 租户分区过滤（空 = 不按租户过滤；非空 = 只取该租户的事件）。
	Tenant string
	// SessionID 会话过滤（空 = 不过滤）。
	SessionID string
	// After 游标下界（**不含**）：只取 ID > After 的事件。
	After uint64
	// Limit 单次返回上限（<= 0 = 不限）。
	Limit int
}

// Reader 可选读面（issue #688）：按条件取一段事件 + 该维度的水位线。
//
// 契约六条：
//
//   - **返回段按 ID 升序且 ID 互异**（严格递增）——调用方据此推进游标；
//   - **租户隔离 fail-closed**：q.Tenant 非空时绝不返回别的租户的事件；
//   - **区间无空洞**：同一 (Tenant, SessionID) 维度内不得跳过本维度已存在的
//     事件。按租户分区（各租户独立 ID 空间）的实现，该维度内 ID 连续；共享
//     ID 空间 + 维度过滤 ⇒ 该维度内允许跳号（存储形态属性，不是本接口的
//     违约），但**不得跨租户返回**；
//   - **水位线**：第二个返回值 = 该查询维度（租户/会话过滤后、**不受
//     After/Limit 限制**）当前的最大游标；0 = 该维度无事件。调用方据此判
//     「已追平」；
//   - **ctx 超时/取消由实现自判**；**error 时不得返回部分结果**——半截结果
//     让「失败」与「成功读到前半段」不可分；
//   - **不得重入、不得阻塞**（同 Store 的接缝约束）；**panic 隔离**：实现不得
//     panic——读面多在接管/补灌路径上被调用，panic 会掀翻调用方的恢复流程；
//     失败一律经 error 返回。
type Reader interface {
	// Read 取一段事件（按 ID 升序）与该查询维度的水位线。
	Read(ctx context.Context, q ReadQuery) ([]Event, uint64, error)
}

// Read 进程内参考实现的读面（并发安全）。
//
// 语义与 Reader 契约同款：升序、租户隔离、维度内连续（进程内 ID 空间连续）、
// 水位线不受 After/Limit 限制。**不得上生产**（与 MemoryStore 同一理由：
// 重启即丢、跨进程不成立）。
func (s *MemoryStore) Read(_ context.Context, q ReadQuery) ([]Event, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Event, 0, len(s.evs))
	var watermark uint64
	for _, ev := range s.evs {
		if q.Tenant != "" && ev.Tenant != q.Tenant {
			continue
		}
		if q.SessionID != "" && ev.SessionID != q.SessionID {
			continue
		}
		// 水位线按**维度内全部事件**算，不受 After/Limit 限制——
		// 它回答的是「这一维度现在到哪儿了」，不是「这次取到了哪儿」。
		if ev.ID > watermark {
			watermark = ev.ID
		}
		if ev.ID <= q.After {
			continue
		}
		if q.Limit > 0 && len(out) >= q.Limit {
			continue
		}
		out = append(out, ev.Clone())
	}
	return out, watermark, nil
}
