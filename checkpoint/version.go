// version.go —— 快照版本字段与迁移缝（issue #687）。
//
// # 为什么需要版本位
//
// 快照跨版本兼容是恢复判据的一部分：内核演进（如 Done 语义调整、Fields 键
// 约定变更）后，旧版本快照被新代码 Load 时要么**静默误读**、要么裸解失败；
// 宿主只能自写 try-chain 式迁移，失败时连「坏在哪一版」都不知道。
//
// # 一个字段承担两件事（刻意的）
//
// SchemaVersion 同时是：
//
//   - **内核自身形状**的版本（Status/Done 语义变更时由内核推进）；
//   - **宿主领域数据**（Fields 键约定）的版本挂点（由宿主推进）。
//
// 两者共用一个字段：快照是**一份**记录，版本号也只有一份。拆成两个字段会出现
// 「内核版已到 v2、领域版还是 v1」的组合，迁移链无从编排（要迁两遍，且两遍
// 的先后可能冲突）。
//
// # 零值 = 初版语义（不是「版本未知」）
//
// 历史快照没有版本字段，零值按初版解释 ⇒ 旧快照**逐字兼容**，不需要宿主做
// 一次性数据迁移就能被新代码读；写回时版本锚推进到初版号，之后的快照都带
// 显式版本。
//
// # 迁移链的形状
//
// 迁移是 (from → to) 的**单步**函数，链由多步串起来：宿主注册
// RegisterMigration(1, 2, fn) 后，Migrate 把 v1 快照迁到 v2。链上任何一步
// 未注册 ⇒ 显式错误（ErrUnknownSchemaVersion，附 from/to），**绝不猜着迁**：
// 猜着迁会把旧语义当新语义读（恢复点错判 ⇒ 已完成的步骤重跑 / 未完成的被
// 当完成），那是静默的正确性事故，比显式失败严重得多。
package checkpoint

import (
	"sync"

	"github.com/oekit/pkg/errors"
)

// SchemaVersionInitial 初版快照语义（无版本字段的历史快照按此版解释）。
const SchemaVersionInitial uint32 = 1

// ErrUnknownSchemaVersion 快照版本无注册迁移（链上缺一环，或目标版本低于
// 快照当前版本，或注册了不推进版本的步）。
//
// 处置：修声明——补注册缺失的那一步迁移，或把目标版本改对；**不得猜着迁**。
var ErrUnknownSchemaVersion = errors.New("checkpoint: 快照版本无注册迁移")

// migration 一步迁移（from → to）。
type migration struct {
	to uint32
	fn func(Snapshot) (Snapshot, error)
}

var (
	migrationsMu sync.RWMutex
	migrations   = map[uint32]migration{}
)

// RegisterMigration 注册一步快照迁移（from → to）。
//
// 重复注册同一 from：后注册者覆盖前者（装配期后写语义）——同一版本区间只能
// 有**一条**有效迁移，两条并存时「谁生效」没有真相。
//
// 迁移函数不得为 nil：那是装配期编程错误，注册时立即 panic（不静默注册一个
// 空步——空步会让迁移链走到那里时静默跳过，形状错位无从发现）。
//
// 迁移函数只应换**形状/领域语义**（Status/Done 的含义、Fields 的键约定），
// 不得改动恢复判定的事实（RunID/Seq）——那是宿主自己的账。
func RegisterMigration(from, to uint32, fn func(Snapshot) (Snapshot, error)) {
	if fn == nil {
		panic("checkpoint: RegisterMigration 的迁移函数不得为 nil")
	}
	migrationsMu.Lock()
	defer migrationsMu.Unlock()
	migrations[from] = migration{to: to, fn: fn}
}

// Migrate 把快照迁到目标版本（宿主在自己的 Load 里调用）。
//
// 走法：从快照当前版本逐步走到 target，每步找 (from → to) 的注册迁移；
// 找不到 ⇒ ErrUnknownSchemaVersion（附 from/to）。快照版本**高于** target ⇒
// 同样报 ErrUnknownSchemaVersion（不降级：降级会丢新语义）。注册了不推进
// 版本的步（to <= from）⇒ 同样报错（否则死循环）。
//
// target 的归属：版本空间由内核与宿主共用，宿主按自己的领域版本推进；传
// target == 当前版本 ⇒ 零步（只做零值归一：版本 0 ⇒ 初版号）。
func Migrate(s Snapshot, target uint32) (Snapshot, error) {
	cur := s.SchemaVersion
	if cur == 0 {
		cur = SchemaVersionInitial
	}
	if target == 0 {
		target = SchemaVersionInitial
	}
	if cur > target {
		return s, errors.Wrap(ErrUnknownSchemaVersion,
			"checkpoint: 快照版本高于目标版本（不降级）",
			"from", cur, "to", target)
	}
	out := s
	out.SchemaVersion = cur
	for cur < target {
		migrationsMu.RLock()
		m, ok := migrations[cur]
		migrationsMu.RUnlock()
		if !ok {
			return s, errors.Wrap(ErrUnknownSchemaVersion,
				"checkpoint: 快照版本链缺一步（未注册迁移）",
				"from", cur, "to", target)
		}
		if m.to <= cur {
			return s, errors.Wrap(ErrUnknownSchemaVersion,
				"checkpoint: 注册的迁移不推进版本（死循环防护）",
				"from", cur, "to", m.to)
		}
		next, err := m.fn(out)
		if err != nil {
			return s, errors.Wrap(err, "checkpoint: 快照版本迁移失败",
				"from", cur, "to", m.to)
		}
		out = next
		out.SchemaVersion = m.to
		cur = m.to
	}
	return out, nil
}
