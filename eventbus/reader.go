// reader.go —— 事件存储的**读面**契约（可选接口；issue #688）。
//
// # 为什么补读面
//
// eventbus.Store 的写面（Insert → 权威游标）已单源，但**读面**此前没有契约：
// 跨副本接管后要重放事件流（事件流是接管的对账面——AGENTS 前提），而
// 「按会话取区间 / 按游标分页 / 租户分区怎么隔离」全在宿主实现里各写一套：
// 同一份事件流，两个宿主读出的段可能不同（一个跳号、一个不过滤租户），
// 而**没有任何判据会红**。
//
// # 与 TailStore 的划界（不是第二份读面）
//
//   - [TailStore] 是**流级尾随**读面：MaxID + ListAfter，契约是「无空洞
//     推进」（#183/#264）——那是 SSE 补灌这类**全流跟随**场景的判据；
//   - 本接口是**分区级查询**读面：按会话 / 租户取区间、分页、限条数——
//     那是「重放某一段」「对账某个会话」这类场景的判据。
//
// 两者互补，不是同一件事的两份实现：尾随读面**必须**满足无空洞推进（它推进
// 的是流级游标，跳号即永久丢帧）；本接口**不承诺**过滤读段的连续性（被过滤
// 掉的事件也是流的一部分，跨分区过滤后 ID 自然不连续）——那条无空洞契约
// 仍归 TailStore，两处不打架。
//
// # 为什么是**可选接口**（拆接口而非扩 Store）
//
// Store 是写面接缝，已被各宿主实现；给它加方法就是破坏性变更（宿主实现
// 一律要改）。读面是**可选能力**：不实现读面的宿主（只要写）不受影响，
// 实现读面的宿主把本契约跑一遍 sidetest.RunEventStore。
package eventbus

import "context"

// ReadQuery 读面查询条件。
//
// 零值语义（全部字段留空）：不限会话、不限租户、从游标 0 起、不限条数
// ——即「从头读全部」。
type ReadQuery struct {
	// SessionID 会话过滤（空串 = 不过滤）。
	//
	// 事件流是**会话级**对账面的载体：跨副本接管重放按会话取段，
	// 混着别的会话的事件会让「重放这一段」变成「重放全世界」。
	SessionID string
	// Tenant 租户过滤（空串 = 不过滤）。
	//
	// 租户作用域的事件存储给每个租户一条独立的 ID 空间与水位线（#275）：
	// 订阅侧按流取用即按租户过滤，不靠载荷自筛（共享 ID 空间做过滤会产生
	// 永久空洞，违反 TailStore 的无空洞契约）。
	Tenant string
	// Cursor 起始游标（**不含**）：只返回 ID > Cursor 的事件。
	//
	// 0 = 从头读。这是「取区间」的唯一入口参数——宿主不必自己比 ID。
	Cursor uint64
	// Limit 单次返回条数上限（<= 0 = 不限）。
	Limit int
}

// Reader 事件存储的**读面**（宿主实现；可选——写面 Store 已足够发事件）。
//
// 契约五条：
//
//   - **游标严格递增**：返回的事件按 ID 升序，ID 互不重复，且全部满足
//     ID > q.Cursor——调用方按返回顺序推进游标，游标不得回退；
//   - **分区过滤正确**：q.SessionID / q.Tenant 非空时，只返回该分区的事件；
//     租户隔离是硬要求（#275：租户作用域存储给每租户独立 ID 空间，
//     读面不得把别的租户的事件混进来——混进来就是**跨租户串账**）；
//   - **条数上限**：q.Limit > 0 时返回条数不超过它（分页的单页上限）；
//   - **水位口径**：第二个返回值 = 本次返回的**最大 ID**（无命中时 = q.Cursor），
//     即「读到哪儿了」；调用方据此推进自己的游标。注意它是**读段水位**，
//     不是流级水位线（后者归 [TailStore.MaxID] / [WatermarkTailStore]）——
//     过滤读的水位不等于流的水位，别拿它当 SSE 的 after 游标；
//   - **失败不得半截**：出错时返回 error 且**不得**同时返回部分事件——
//     「读失败」与「读到前半段」必须可分，否则调用方会把半截当完整段。
//
// 接缝约束与 [Store] 同款（#400）：
//
//   - **不得重入**：实现不得回调本次读面（重入会把读游标读乱）；
//   - **不得阻塞**：实现须遵守 ctx 的超时/取消并自设上界——一次读卡住会
//     拖住调用方的读循环；
//   - **panic 隔离**：实现不得 panic（panic 会掀翻调用方的读循环）；失败
//     一律经 error 返回。
type Reader interface {
	// Read 按查询条件读一段事件（见 [ReadQuery] 与本接口的契约五条）。
	Read(ctx context.Context, q ReadQuery) ([]Event, uint64, error)
}

// Read 实现进程内参考实现的读面（分区过滤 + 分页 + 游标推进）。
//
// 参考实现的 ID 空间是**全局共享**的一条（不按租户分空间），故租户过滤
// 读出的段 ID 不连续——那属流级无空洞契约的范畴（见 [TailStore]），
// 本方法只承诺「升序 + 不重复 + 过滤正确」。
func (s *MemoryStore) Read(_ context.Context, q ReadQuery) ([]Event, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Event, 0)
	watermark := q.Cursor
	for _, ev := range s.evs {
		if ev.ID <= q.Cursor {
			continue
		}
		if q.SessionID != "" && ev.SessionID != q.SessionID {
			continue
		}
		if q.Tenant != "" && ev.Tenant != q.Tenant {
			continue
		}
		if q.Limit > 0 && len(out) >= q.Limit {
			break
		}
		out = append(out, ev.Clone())
		watermark = ev.ID
	}
	return out, watermark, nil
}

// 编译期断言：进程内参考实现满足读面接缝。
var _ Reader = (*MemoryStore)(nil)
