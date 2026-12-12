// Package checkpoint 编排续跑契约：编排进度快照的**存取边界**与**恢复判定机制**。
//
// 生命周期: Stable（v0.33.0 定级）——只允许 additive 变更（新增导出符号 /
// 新增方法且给零值默认实现 / 新增错误值）；改签名、改语义、改默认值、
// 删导出符号都算 breaking，判定规则与变更流程见 docs/api-compat.md，
// 逐包理由见 api-lifecycle.yaml。
//
// # 为什么需要这个包
//
// 「编排是代码，LLM 只做单环节」的必然推论是「崩溃后能接着跑」。此前本仓把编排
// 状态全押在宿主 DB 上（eventbus 的模块说明写明「持久化在发布点由宿主负责」），
// 内核自己回答不了两个问题：
//
//  1. 这一步执行到哪了？
//  2. 进程重启后该从哪继续？
//
// 这不是宿主能替内核决定的——它决定的是编排语义，不是存储布局。
//
// # 关键取舍：续跑而非重放
//
// 恢复有两种形态，处置完全不同：
//
//   - **重放**：从第一步重跑。编排是代码所以结果是确定的，但**已产生的副作用会再来一次**。
//   - **续跑**：只跑未完成的部分。副作用不重复，但代价是依赖快照足够可信。
//
// 本包选续跑，并把该选择做成**可机械判定的纯函数**（BuildPlan），而不是留给宿主
// 在崩溃那一刻临场决定——临场决定必然选最坏的那个。
//
// # 边界
//
// 与 contract 同口径：**编排语义字段定死，领域字段走开放键**。
// 内核解释 Done/Seq/Status，不解释 Fields 里的任何键。
package checkpoint

import (
	"context"

	"github.com/oekit/pkg/errors"
)

// 哨兵错误。宿主实现 Load 时无记录**必须**返回 ErrNotFound，
// 不得返回 (零值, nil)——那会被上游误判成「这个 run 从没跑过」从而全量重跑，
// 重复副作用正是续跑要避免的那件事。
var (
	// ErrNotFound 该 runID 无进度快照（首次执行的正常情形）。
	ErrNotFound = errors.New("编排进度快照不存在")

	// ErrStaleSeq 快照序号未严格递增，被单调闸拒绝。
	ErrStaleSeq = errors.New("编排进度快照序号回退")
)

// Snapshot 一次编排进度快照。
//
// 粒度约定：**每完成一个步骤落一次**。粒度更细则恢复点更精确但写放大，
// 更粗则在崩溃时重做更多——宿主按自己副作用的代价选，本包不定死。
type Snapshot struct {
	// RunID 编排运行标识（宿主分配，须稳定且可跨进程重建）。
	RunID string

	// Seq 单调序号。同一 RunID 下**严格递增**（见 SeqGate）。
	// 取 0 表示「尚无快照」。
	Seq uint64

	// Status 编排语义状态，取值见 contract 包的状态常量集。
	// 内核据此判「这次运行是否已终结」，不解释具体语义。
	Status string

	// Done 已完成步骤的 ID，**无序要求**（按完成顺序追加即可）。
	// 内核按**依赖**判定可信边界，不依赖这里的顺序。
	Done []string

	// Fields 宿主领域状态走开放键（目标、策略档、租户……）。
	// 内核不解释键的含义、不校验、不假设它存在。
	Fields map[string]string

	// SchemaVersion 快照的**形状版本**（issue #687）。
	//
	// 零值 = 初版语义（SchemaVersionInitial）：历史快照（无版本字段）逐字
	// 兼容，不需要一次性数据迁移。宿主按自己的领域版本推进它，并用
	// RegisterMigration / Migrate 声明版本间的迁移（见 version.go）。
	//
	// **使用版本位的宿主必须逐字保真该字段**（Save/Load 往返不得丢）——
	// 字段被存储实现丢掉 ⇒ 版本锚失效，旧快照被当新语义读。
	SchemaVersion uint32
}

// Clone 深拷贝快照——**保留引用**的 Store 实现的防御面（issue #554）。
//
// Store 的拷贝义务按「是否持引用」分界，不一刀切：
//
//   - **同步消费**（Save 内序列化/写线即弃，不保留 s 或其任何别名）：
//     **无需拷贝**——落库事实在 Save 返回那一刻已定，调用方后续改动无从
//     影响它。这类实现每步省一次 Done 深拷贝（100 步 ~1.8KB，BENCH-BASELINE
//     Checkpoint 段记档的写放大就是这份防御拷贝）。
//   - **保留引用**（内存表、延迟序列化等持有 s / Done / Fields 别名）：
//     **必须 Clone**——快照若被调用方在落库后继续改动，恢复判定的依据就
//     不再可信。
//
// Clone 全防三个改写面（缺一即静默别名 bug，改动本函数先读这三条）：
//
//  1. Done 元素改写（done[i] = "x"）——切片头共享时直接写穿 ⇒ 整段复制；
//  2. Done 追加写穿（append 打穿共享底层数组的空闲位）⇒ 复制到独立数组；
//  3. Fields 键值写穿（map 引用共享）⇒ 整表复制。
//
// 字符串值本身不可变（复制的是头），map 值同为 string——不需要逐字符深挖。
func (s Snapshot) Clone() Snapshot {
	out := s
	if s.Done != nil {
		out.Done = append([]string(nil), s.Done...)
	}
	if s.Fields != nil {
		out.Fields = make(map[string]string, len(s.Fields))
		for k, v := range s.Fields {
			out.Fields[k] = v
		}
	}
	return out
}

// Store 进度快照的存取边界（唯一接缝）。
//
// 实现须保证：
//   - Save 对同一 (RunID, Seq) 重复调用**幂等**，不得产生第二份记录；
//   - Load 无记录时返回 ErrNotFound，不得返回 (零值, nil)；
//   - 并发安全（编排可能从多个环节同时落库）；
//   - **不持未拷贝的引用**：同步消费（序列化即弃）无需拷贝；保留 s 及其
//     切片/map 别名的实现必须先 Clone（分界与三改写面见 Clone 的文档，
//     issue #554）；
//   - **使用版本位时逐字保真 SchemaVersion**（issue #687）：字段被存储实现
//     丢掉 ⇒ 版本锚失效，旧快照被当新语义读；不使用版本位的宿主不受影响
//     （零值即初版语义）。
type Store interface {
	Save(ctx context.Context, s Snapshot) error
	Load(ctx context.Context, runID string) (Snapshot, error)
}

