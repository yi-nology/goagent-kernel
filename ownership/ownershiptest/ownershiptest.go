// Package ownershiptest 所有权权威（ownership.Authority / Fencer）的
// **共享契约测试套件**（issue #631）。
//
// 生命周期: Experimental（v0.91.0 定级）——语义随 ownership 契约演进，
// 晋级三维判据见 docs/MATURITY.md。
//
// # 为什么需要它
//
// 权威的「换代正确性」无法靠「看起来对」保证：两阶段转移 + fence 的判定
// 分散在 Owner / BeginTransfer / ConfirmTransfer / Fence 四个入口，宿主的
// 持久化权威实现（共享表 / 事务边界 / 选主）每家都要自己写一遍——各写
// 一遍必然各判一套，漂移开到没人发现为止。这正是本仓「跨包契约的规则
// 只能有一份，且要有端到端用例」纪律要防的事；INVARIANTS.md
// task-ownership 行已把「ownership 侧无共享契约套件」登记为缺口，本包清偿。
//
// 范式沿用 sidetest / boardtest（同一家族）：共享套件 + **硬失败，不静默
// 跳过**；先接本仓 MemoryAuthority（「套件 ↔ 本仓参考实现」惯例），下游
// 接入即验收。
//
// # 接入契约（统一判据，#635 口径）
//
//   - **入口清单**：`Run`（唯一入口，11 个场景必须全跑——接到什么程度算接
//     的答案是「全部」；没有可选子集）。
//
//   - **硬失败口径**：套件入口一律 `t.Fatalf` / `t.Errorf`，不 `t.Skip`。
//     显式接入＝声明「这个实现要满足所有权权威契约」，跳过场景等于把
//     「我没测过」伪装成「我通过了」。
//
//   - **接入方式**：下游 CI 里声明一层
//     `TestAuthorityContract(t *testing.T) { ownershiptest.Run(t, factory) }`，
//     factory 返回**全新**的 Authority 实例（每个场景一份，互不污染）；
//     「下游接了」的登记形态见 docs/CONTRACT-ADOPTION.md。
//
//   - **最小适配样板**（10 行内）：
//
//     func newAuthority(t *testing.T) ownership.Authority {
//     a, err := ownership.NewMemoryAuthority(ownership.RegionMap{
//     "d-1": "region-a", "d-2": "region-b",
//     })
//     if err != nil { t.Fatal(err) }
//     return a
//     }
//     func TestAuthorityContract(t *testing.T) { ownershiptest.Run(t, newAuthority) }
//
// # 覆盖了什么（11 场景，每条对应一个真实失效形态）
//
//  1. initial_facts                Owner/Mapping 是可查事实；未知域显式拒绝
//  2. fence_accepts_current_owner  当前权威的提交放行
//  3. fence_rejects_forgeries      伪造令牌 / 伪造候选代次 fail-closed
//  4. begin_keeps_current_authority  提案不改变当前授权；候选代次 = 当前+1
//  5. pending_keeps_owner          提案期间现任提交仍放行（不出现「无人可提交」窗口）
//  6. confirm_requires_receipt     错回执 / 错确认方 / 无提案，各有可判拒绝
//  7. confirm_switches_atomically  确认是一次原子换代（区域/代次/令牌同时换，无半代状态）
//  8. confirm_idempotent_latest    对最近一次已确认提案幂等（重复确认同授权）
//  9. supersede_kills_old_receipt  新提案取代旧提案；旧回执确认必拒 ErrNoTransfer
//  10. epochs_strictly_monotonic   代次严格递增、不复用、不回退
//  11. concurrent_confirm_one_gen  并发确认不产生两代（全部收敛到同一授权）
package ownershiptest

import (
	"sync"
	"testing"

	"github.com/oekit/concurrency/async"
	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/ownership"
)

// Factory 构造被测权威实现。每个场景调用一次，构造一份**全新**实现
// （场景间不得共享状态）；实现的后台资源由 factory 经 t.Cleanup 清理。
// 映射至少两个区域、至少一个任务域——单区域形态（ownership.Local）不支持
// 转移，不在本套件判定范围。
type Factory func(t *testing.T) ownership.Authority

// 场景用的固定拓扑（合成数据）：两域两区域，d-1 从 region-a 起家。
const (
	suiteDomain = ownership.Domain("d-1")
	suiteFrom   = ownership.Region("region-a")
	suiteTo     = ownership.Region("region-b")
)

// Run 跑完整契约场景（11 个子测试，任何一个失败即实现违反契约）。
func Run(t *testing.T, factory Factory) {
	t.Helper()
	t.Run("initial_facts", func(t *testing.T) { runInitialFacts(t, factory) })
	t.Run("fence_accepts_current_owner", func(t *testing.T) { runFenceAcceptsOwner(t, factory) })
	t.Run("fence_rejects_forgeries", func(t *testing.T) { runFenceRejectsForgeries(t, factory) })
	t.Run("begin_keeps_current_authority", func(t *testing.T) { runBeginKeepsAuthority(t, factory) })
	t.Run("pending_keeps_owner", func(t *testing.T) { runPendingKeepsOwner(t, factory) })
	t.Run("confirm_requires_receipt", func(t *testing.T) { runConfirmRequiresReceipt(t, factory) })
	t.Run("confirm_switches_atomically", func(t *testing.T) { runConfirmSwitchesAtomically(t, factory) })
	t.Run("confirm_idempotent_latest", func(t *testing.T) { runConfirmIdempotentLatest(t, factory) })
	t.Run("supersede_kills_old_receipt", func(t *testing.T) { runSupersedeKillsOldReceipt(t, factory) })
	t.Run("epochs_strictly_monotonic", func(t *testing.T) { runEpochsStrictlyMonotonic(t, factory) })
	t.Run("concurrent_confirm_one_gen", func(t *testing.T) { runConcurrentConfirmOneGen(t, factory) })
}

// newSuiteAuthority 构造被测实现并取 d-1 的初始授权（场景公共前置）。
func newSuiteAuthority(t *testing.T, factory Factory) (ownership.Authority, ownership.Grant) {
	t.Helper()
	a := factory(t)
	if a == nil {
		t.Fatalf("factory 返回了 nil 实现")
	}
	grant, err := a.Owner(t.Context(), suiteDomain)
	if err != nil {
		t.Fatalf("取初始授权失败: %v", err)
	}
	return a, grant
}

// begin 发起一次 d-1 → region-b 的转移（场景公共步骤）。
func begin(t *testing.T, a ownership.Authority, grant ownership.Grant) ownership.Transfer {
	return beginTo(t, a, grant, suiteTo)
}

// beginTo 发起一次 d-1 → to 的转移（目标不得等于现任区域）。
func beginTo(t *testing.T, a ownership.Authority, grant ownership.Grant, to ownership.Region) ownership.Transfer {
	t.Helper()
	tr, err := a.BeginTransfer(t.Context(), ownership.TransferRequest{
		Domain: suiteDomain, From: grant.Region, Token: grant.Token, To: to,
	})
	if err != nil {
		t.Fatalf("发起转移失败: %v", err)
	}
	return tr
}

// confirm 以正确回执完成确认（场景公共步骤）。
func confirm(t *testing.T, a ownership.Authority, tr ownership.Transfer) ownership.Grant {
	t.Helper()
	grant, err := a.ConfirmTransfer(t.Context(), ownership.ConfirmRequest{ID: tr.ID, Token: tr.Token, By: suiteTo})
	if err != nil {
		t.Fatalf("确认转移失败: %v", err)
	}
	return grant
}

// runInitialFacts Owner/Mapping 是可查事实；未知域显式拒绝。
func runInitialFacts(t *testing.T, factory Factory) {
	a, grant := newSuiteAuthority(t, factory)
	if grant.Domain != suiteDomain || grant.Region != suiteFrom {
		t.Fatalf("初始授权域/区域不符： %+v", grant)
	}
	if grant.Epoch == 0 {
		t.Fatal("初始代次为 0——0 不是一次真实授权")
	}
	if grant.Token == "" {
		t.Fatal("授权令牌为空——令牌由权威铸造，不得缺位")
	}
	m, err := a.Mapping(t.Context())
	if err != nil {
		t.Fatalf("Mapping 失败: %v", err)
	}
	if m[suiteDomain] != suiteFrom {
		t.Fatalf("映射与 Owner 不一致：mapping=%v grant=%+v", m, grant)
	}
	if _, err := a.Owner(t.Context(), "no-such-domain"); !errors.Is(err, ownership.ErrUnknownDomain) {
		t.Fatalf("未知域必须报 ErrUnknownDomain，实得 %v", err)
	}
}

// runFenceAcceptsOwner 当前权威的提交放行。
func runFenceAcceptsOwner(t *testing.T, factory Factory) {
	a, grant := newSuiteAuthority(t, factory)
	if err := a.Fence(t.Context(), grant.Commit()); err != nil {
		t.Fatalf("当前权威的提交应放行: %v", err)
	}
}

// runFenceRejectsForgeries 伪造令牌 / 伪造候选代次 fail-closed。
func runFenceRejectsForgeries(t *testing.T, factory Factory) {
	a, grant := newSuiteAuthority(t, factory)
	forgedToken := grant.Commit()
	forgedToken.Token = "forged-token"
	if err := a.Fence(t.Context(), forgedToken); !errors.Is(err, ownership.ErrTokenMismatch) {
		t.Fatalf("伪造令牌必须 ErrTokenMismatch，实得 %v", err)
	}
	forgedEpoch := grant.Commit()
	forgedEpoch.Epoch = grant.Epoch + 1
	if err := a.Fence(t.Context(), forgedEpoch); !errors.Is(err, ownership.ErrEpochUnconfirmed) {
		t.Fatalf("伪造候选代次必须 ErrEpochUnconfirmed，实得 %v", err)
	}
}

// runBeginKeepsAuthority 提案不改变当前授权；候选代次 = 当前+1。
func runBeginKeepsAuthority(t *testing.T, factory Factory) {
	a, grant := newSuiteAuthority(t, factory)
	tr := begin(t, a, grant)
	if tr.Candidate != grant.Epoch+1 {
		t.Fatalf("候选代次 %d ≠ 当前 %d + 1", tr.Candidate, grant.Epoch)
	}
	if tr.From != grant.Region || tr.To != suiteTo {
		t.Fatalf("提案的起讫区域不符: %+v", tr)
	}
	after, err := a.Owner(t.Context(), suiteDomain)
	if err != nil {
		t.Fatal(err)
	}
	if after.Token != grant.Token || after.Epoch != grant.Epoch {
		t.Fatalf("提案改变了当前授权（ %+v → %+v）——确认前不得换代", grant, after)
	}
}

// runPendingKeepsOwner 提案期间现任提交仍放行（不出现「无人可提交」窗口）。
func runPendingKeepsOwner(t *testing.T, factory Factory) {
	a, grant := newSuiteAuthority(t, factory)
	tr := begin(t, a, grant)
	if err := a.Fence(t.Context(), grant.Commit()); err != nil {
		t.Fatalf("提案期间现任提交应放行（提案不剥夺现任权威）: %v", err)
	}
	_ = tr
}

// runConfirmRequiresReceipt 错回执 / 错确认方 / 无提案，各有可判拒绝。
func runConfirmRequiresReceipt(t *testing.T, factory Factory) {
	a, grant := newSuiteAuthority(t, factory)
	if _, err := a.ConfirmTransfer(t.Context(), ownership.ConfirmRequest{ID: "no-such-transfer", Token: "no-such-receipt", By: suiteTo}); !errors.Is(err, ownership.ErrNoTransfer) {
		t.Fatalf("无提案确认必须 ErrNoTransfer，实得 %v", err)
	}
	tr := begin(t, a, grant)
	if _, err := a.ConfirmTransfer(t.Context(), ownership.ConfirmRequest{ID: tr.ID, Token: tr.Token, By: "region-c"}); !errors.Is(err, ownership.ErrNotTarget) {
		t.Fatalf("非目标区域确认必须 ErrNotTarget，实得 %v", err)
	}
	if _, err := a.ConfirmTransfer(t.Context(), ownership.ConfirmRequest{ID: tr.ID, Token: "wrong-receipt", By: suiteTo}); err == nil {
		t.Fatal("错回执确认必须被拒")
	}
}

// runConfirmSwitchesAtomically 确认是一次原子换代：区域/代次/令牌同时换，
// 无半代状态；旧代提交必拒、新代放行、映射已切。
func runConfirmSwitchesAtomically(t *testing.T, factory Factory) {
	a, grant := newSuiteAuthority(t, factory)
	tr := begin(t, a, grant)
	newGrant := confirm(t, a, tr)
	if newGrant.Region != suiteTo || newGrant.Epoch != tr.Candidate || newGrant.Token == grant.Token {
		t.Fatalf("换代不完整（grant=%+v candidate=%d）——区域/代次/令牌必须同时换", newGrant, tr.Candidate)
	}
	after, err := a.Owner(t.Context(), suiteDomain)
	if err != nil || after.Token != newGrant.Token {
		t.Fatalf("Owner 快照与新授权不一致（%+v vs %+v，err=%v）", after, newGrant, err)
	}
	m, err := a.Mapping(t.Context())
	if err != nil || m[suiteDomain] != suiteTo {
		t.Fatalf("确认后映射必须指向新区域（%v，err=%v）", m, err)
	}
	if err := a.Fence(t.Context(), grant.Commit()); !errors.Is(err, ownership.ErrStaleEpoch) {
		t.Fatalf("旧代提交必须 ErrStaleEpoch，实得 %v", err)
	}
	if err := a.Fence(t.Context(), newGrant.Commit()); err != nil {
		t.Fatalf("新权威提交应放行: %v", err)
	}
}

// runConfirmIdempotentLatest 对最近一次已确认提案幂等：重复确认返回同一授权，
// 代次不二次推进。
func runConfirmIdempotentLatest(t *testing.T, factory Factory) {
	a, grant := newSuiteAuthority(t, factory)
	tr := begin(t, a, grant)
	first := confirm(t, a, tr)
	second, err := a.ConfirmTransfer(t.Context(), ownership.ConfirmRequest{ID: tr.ID, Token: tr.Token, By: suiteTo})
	if err != nil {
		t.Fatalf("对最近已确认提案的重复确认应幂等: %v", err)
	}
	if second.Token != first.Token || second.Epoch != first.Epoch {
		t.Fatalf("重复确认不得产生新授权（%+v vs %+v）", second, first)
	}
	if _, err := a.ConfirmTransfer(t.Context(), ownership.ConfirmRequest{ID: "stale-id", Token: "stale", By: suiteTo}); !errors.Is(err, ownership.ErrNoTransfer) {
		t.Fatalf("被取代/未知提案确认必须 ErrNoTransfer，实得 %v", err)
	}
	_ = grant
}

// runSupersedeKillsOldReceipt 新提案取代旧提案：ID 更换，旧回执确认必拒。
func runSupersedeKillsOldReceipt(t *testing.T, factory Factory) {
	a, grant := newSuiteAuthority(t, factory)
	first := begin(t, a, grant)
	second := begin(t, a, grant)
	if first.ID == second.ID {
		t.Fatal("重复发起复用了提案 ID——取代必须是显式的")
	}
	if _, err := a.ConfirmTransfer(t.Context(), ownership.ConfirmRequest{ID: first.ID, Token: first.Token, By: suiteTo}); !errors.Is(err, ownership.ErrNoTransfer) {
		t.Fatalf("被取代提案的回执确认必须 ErrNoTransfer，实得 %v", err)
	}
	newGrant := confirm(t, a, second)
	if newGrant.Epoch != second.Candidate {
		t.Fatalf("确认结果未兑现候选代次（%d vs %d）", newGrant.Epoch, second.Candidate)
	}
}

// runEpochsStrictlyMonotonic 连续两次换代：代次严格递增、不复用、不回退。
// 第二跳转回 region-a（目标不得等于现任区域）。
func runEpochsStrictlyMonotonic(t *testing.T, factory Factory) {
	a, grant := newSuiteAuthority(t, factory)
	first := confirm(t, a, begin(t, a, grant))
	tr2 := beginTo(t, a, first, suiteFrom)
	second, err := a.ConfirmTransfer(t.Context(), ownership.ConfirmRequest{ID: tr2.ID, Token: tr2.Token, By: suiteFrom})
	if err != nil {
		t.Fatalf("第二跳确认失败: %v", err)
	}
	if second.Epoch != first.Epoch+1 {
		t.Fatalf("连续换代必须逐次 +1（%d → %d）", first.Epoch, second.Epoch)
	}
	if second.Token == first.Token {
		t.Fatal("换代必须重铸令牌（复用令牌 = 旧持有者凭旧令牌冒充新权威）")
	}
}

// runConcurrentConfirmOneGen 并发确认同一回执：全部收敛到同一授权，
// 代次恰好推进到候选代次（不得产生两代、不得跳号）。
func runConcurrentConfirmOneGen(t *testing.T, factory Factory) {
	a, grant := newSuiteAuthority(t, factory)
	tr := begin(t, a, grant)

	const workers = 8
	var mu sync.Mutex
	grants := make([]ownership.Grant, 0, workers)
	var firstErr error
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		async.GoSafe(func() {
			defer wg.Done()
			g, err := a.ConfirmTransfer(t.Context(), ownership.ConfirmRequest{ID: tr.ID, Token: tr.Token, By: suiteTo})
			mu.Lock()
			defer mu.Unlock()
			if err != nil && firstErr == nil {
				firstErr = err
				return
			}
			if err == nil {
				grants = append(grants, g)
			}
		})
	}
	wg.Wait()
	if firstErr != nil {
		t.Fatalf("并发确认不得有实现侧失败（幂等收敛）： %v", firstErr)
	}
	if len(grants) != workers {
		t.Fatalf("并发确认收敛数 %d ≠ %d", len(grants), workers)
	}
	for _, g := range grants[1:] {
		if g.Token != grants[0].Token || g.Epoch != grants[0].Epoch {
			t.Fatalf("并发确认产生了两代（%+v vs %+v）", grants[0], g)
		}
	}
	if grants[0].Epoch != tr.Candidate {
		t.Fatalf("并发确认后代次 %d ≠ 候选 %d", grants[0].Epoch, tr.Candidate)
	}
}
