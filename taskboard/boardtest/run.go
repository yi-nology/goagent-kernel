// run.go —— 套件入口与场景清单（boardtest.go 是包文档与类型面；
// 本文件只搬入口装配，判据本体在各 run*.go）。

package boardtest

import (
	"fmt"
	"testing"
)

// DefaultClaimWorkers 大规模并发认领档位的缺省 agent 数。
const DefaultClaimWorkers = 100

// Config 套件参数（零值 = 缺省档位）。
type Config struct {
	// ClaimWorkers 大规模并发认领判据的 agent 数（零值 = DefaultClaimWorkers）。
	//
	// 套件固定另跑一档 10；本值是「生产量级」那一档，宿主按自己的并发量调
	// ——存储只要过小规模并发就能过套件的时代结束了（issue #97）。
	// 负值在套件启动时即报错：写错的配置要让人看到，不静默回落缺省。
	ClaimWorkers int
}

// Run 跑整套契约判据（缺省规模档位：10 与 100 个 agent）。
func Run(t *testing.T, factory Factory) {
	t.Helper()
	RunConfig(t, factory, Config{})
}

// RunConfig 跑整套契约判据，并发规模可配置（issue #97）。
//
// 每个子测试独立调用 factory（各条例句互不污染）。
func RunConfig(t *testing.T, factory Factory, cfg Config) {
	t.Helper()
	big := cfg.ClaimWorkers
	if big == 0 {
		big = DefaultClaimWorkers
	}
	if big < 0 {
		t.Fatalf("Config.ClaimWorkers 不能为负（实得 %d）", big)
	}

	t.Run("并发认领只有一个赢家", func(t *testing.T) { runConcurrentClaimSingleWinner(t, factory) })
	t.Run("并发认领 10 个 agent 恰好一个赢家", func(t *testing.T) { runConcurrentClaimAtScale(t, factory, 10) })
	if big != 10 {
		t.Run(fmt.Sprintf("并发认领 %d 个 agent 恰好一个赢家", big),
			func(t *testing.T) { runConcurrentClaimAtScale(t, factory, big) })
	}
	t.Run("令牌由存储铸造", func(t *testing.T) { runTokenMintedByStorage(t, factory) })
	t.Run("非持有者释放被拒", func(t *testing.T) { runNonHolderReleaseRejected(t, factory) })
	t.Run("旧令牌重用被拒", func(t *testing.T) { runStaleTokenReuseRejected(t, factory) })
	t.Run("跨任务令牌复用被拒", func(t *testing.T) { runCrossTaskTokenRejected(t, factory) })
	t.Run("重复令牌并发提交恰好一人成功", func(t *testing.T) { runDuplicateTokenOneWinner(t, factory) })
	t.Run("依赖未完成不得认领", func(t *testing.T) { runBlockedClaimRejected(t, factory) })
	t.Run("词表外状态不得认领", func(t *testing.T) { runUnknownStateClaimRejected(t, factory) })
	t.Run("完成后不得重开", func(t *testing.T) { runTerminalNoReopen(t, factory) })
	t.Run("失败的任务可重新认领", func(t *testing.T) { runFailedTaskReclaimable(t, factory) })
	t.Run("租约过期可被接管", func(t *testing.T) { runExpiredTakeover(t, factory) })
	t.Run("过期接管后旧持有者提交被拒", func(t *testing.T) { runTakeoverRejectsStaleSubmit(t, factory) })
	t.Run("租约过期后完成被拒", func(t *testing.T) { runCompleteRejectsExpiredLease(t, factory) })
	t.Run("接管代次严格递增", func(t *testing.T) { runTakeoverFenceIncrements(t, factory) })
	t.Run("长任务续期后可继续持有", func(t *testing.T) { runRenewKeepsLongTask(t, factory) })
	t.Run("旧令牌续期被拒", func(t *testing.T) { runRenewRejectsStaleToken(t, factory) })
	t.Run("快照不共享 Deps 底层数组", func(t *testing.T) { runSnapshotDepsIsolated(t, factory) })
}
