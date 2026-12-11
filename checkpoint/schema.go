// schema.go —— 快照的 schema 版本与迁移缝（issue #687）。
//
// # 为什么需要版本位
//
// 快照是**跨版本**的产物：进程重启后读回的快照可能由旧版本内核写下，而内核
// 自身仍在演进（Done 语义调整、Status 取值增删、Fields 键约定变更）。
// 没有版本位时，旧快照被新代码读到的后果只有两种：**静默误读**（按新语义
// 解读旧数据，恢复点悄悄偏了）与**裸解失败**（字段形状变了直接报错，而
// 宿主连「坏在哪一版」都不知道）。
//
// 领域数据（Fields 开放键）的版本管理归宿主；本文件只管**内核自身的形状
// 演进**——那部分是内核的责任，不该让每个宿主自写 try-chain 式迁移。
//
// # 版本号口径
//
//   - 零值 = **初版语义**：未携带版本号的旧快照（历史落库的行）按初版读，
//     零值兼容是硬承诺（不迁移、不报错、不改写）；
//   - 当前内核理解的版本 = [SchemaVersionCurrent]；
//   - 快照版本**高于**当前内核 ⇒ 显式报错（不猜、不降级）：那是用新内核写的
//     快照被旧内核读到，降级解读会静默误读。
//
// # 迁移缝怎么用（内核演进时的三步）
//
//  1. 内核把 [SchemaVersionCurrent] 抬到 N+1；
//  2. 内核注册 N → N+1 的迁移函数（[RegisterMigration]）；
//  3. 宿主在读回快照后调用 [Migrate]（或用 [LoadMigrated] 一步到位）。
//
// 迁移链按版本号逐步推进：每个版本**至多一条出边**（注册表按 from 建索引），
// 链上任何一步缺失 ⇒ 显式报错（附 from/to），不静默按现版本解读。
package checkpoint

import (
	"context"
	"sync"

	"github.com/oekit/pkg/errors"
)

// SchemaVersionCurrent 当前内核理解的快照 schema 版本。
//
// 零值 = 初版语义（历史快照零兼容）。内核演进快照形状时把它抬到下一版，
// 并注册对应迁移（见本文件头「迁移缝怎么用」）。
const SchemaVersionCurrent uint32 = 0

// ErrUnknownSchemaVersion 快照 schema 版本没有可用的迁移路径。
//
// 两种触发：① 该版本未注册出边（迁移链断了）；② 快照版本高于当前内核
// （旧内核读新快照，不支持降级）。两种都不是「读不懂数据」而是「读不懂
// 版本」——排障方向是查发版/迁移登记，不是查数据内容。
var ErrUnknownSchemaVersion = errors.New("checkpoint: 快照 schema 版本没有可用的迁移路径")

// Migration 一步快照迁移（from → to）。
//
// 迁移函数拿到的是**上一版语义**的快照，返回**下一版语义**的快照；
// 迁移链上的版本号由本包统一改写（函数不必自己设 SchemaVersion）。
type Migration func(Snapshot) (Snapshot, error)

// migrationEdge 迁移链上的一条边。
type migrationEdge struct {
	to uint32
	fn Migration
}

var (
	// migrationMu 迁移注册表的并发保护（注册表是包级状态，可能被多个
	// 装配点并发注册）。
	migrationMu sync.RWMutex
	// migrations 迁移注册表：from → 该版本的唯一出边。
	//
	// 一个版本至多一条出边（链是函数式的）：重复注册同一 from 会在装配期
	// panic（编程错误，不静默覆盖——覆盖会让链的语义取决于注册顺序）。
	migrations = map[uint32]migrationEdge{}
)

// RegisterMigration 注册一条快照迁移边（from → to）。
//
// 装配期调用（通常是 init 或包级 var）。三条硬要求（违反即 panic，属编程
// 错误，不静默降级）：
//
//   - fn 非 nil；
//   - from != to（自环不是迁移）；
//   - from 尚未注册出边（一个版本至多一条出边，见本文件头）。
//
// panic 而非返回 error：这是**装配期**的编程错误（链画错了），不是运行期
// 的可恢复失败——让它在启动时就响，比在恢复时才发现「快照读不懂」便宜得多。
func RegisterMigration(from, to uint32, fn Migration) {
	if fn == nil {
		panic("checkpoint: 迁移函数不得为 nil")
	}
	if from == to {
		panic("checkpoint: 迁移的 from 与 to 不得相同")
	}
	migrationMu.Lock()
	defer migrationMu.Unlock()
	if _, exists := migrations[from]; exists {
		panic("checkpoint: 该快照版本已注册过出边")
	}
	migrations[from] = migrationEdge{to: to, fn: fn}
}

// Migrate 把快照迁到当前内核版本（[SchemaVersionCurrent]）。
//
// 已经是当前版本 ⇒ 原样返回（零迁移成本）。版本更高 ⇒ 显式报错（不支持
// 降级）。版本更低 ⇒ 按注册表逐步走迁移链；链上任何一步缺失 ⇒ 显式报错
// （[ErrUnknownSchemaVersion]，附 from/to）。
//
// 宿主在读回快照后调它；不想自己串 Load + Migrate 就用 [LoadMigrated]。
func Migrate(s Snapshot) (Snapshot, error) {
	return MigrateTo(s, SchemaVersionCurrent)
}

// MigrateTo 把快照迁到指定版本（迁移链按注册表逐步推进）。
//
// 显式给出目标版本，是为了**迁移链可测**：注册表是包级状态，而
// [SchemaVersionCurrent] 是编译期常量——内核演进时抬高它，测试里则用
// MigrateTo 走到链上的中间版本，不必改动全局常量。
func MigrateTo(s Snapshot, target uint32) (Snapshot, error) {
	cur := s.SchemaVersion
	for cur != target {
		if cur > target {
			return Snapshot{}, errors.Wrapf(ErrUnknownSchemaVersion,
				"快照 schema 版本 %d 高于目标版本 %d（不支持降级解读）", cur, target)
		}
		migrationMu.RLock()
		edge, ok := migrations[cur]
		migrationMu.RUnlock()
		if !ok {
			return Snapshot{}, errors.Wrapf(ErrUnknownSchemaVersion,
				"快照 schema 版本 %d 没有已注册的迁移路径（目标 %d）", cur, target)
		}
		next, err := edge.fn(s)
		if err != nil {
			return Snapshot{}, errors.Wrapf(err,
				"快照 schema 版本 %d → %d 的迁移失败", cur, edge.to)
		}
		next.SchemaVersion = edge.to
		s = next
		cur = edge.to
	}
	return s, nil
}

// LoadMigrated 从存储取快照并迁到当前版本（[SchemaVersionCurrent]）。
//
// 存储无记录 ⇒ [ErrNotFound] 原样回传（首次执行的正常情形，不得被迁移
// 逻辑改写形状）。取回的快照按 [Migrate] 迁到当前版本。
//
// 为什么给宿主这一步：迁移缝在**内核**侧，宿主不该自己写 try-chain；
// 「读回 + 迁移」两步合成一步，宿主少一处可以写错的地方。
func LoadMigrated(ctx context.Context, st Store, runID string) (Snapshot, error) {
	return LoadMigratedTo(ctx, st, runID, SchemaVersionCurrent)
}

// LoadMigratedTo 从存储取快照并迁到指定版本（见 [LoadMigrated] 与 [MigrateTo]）。
func LoadMigratedTo(ctx context.Context, st Store, runID string, target uint32) (Snapshot, error) {
	if st == nil {
		return Snapshot{}, ErrStoreMissing
	}
	snap, err := st.Load(ctx, runID)
	if err != nil {
		return Snapshot{}, err
	}
	return MigrateTo(snap, target)
}
