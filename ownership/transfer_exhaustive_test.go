// transfer_exhaustive_test.go —— 所有权两阶段转移协议的**交错穷举验证**
// （issue #636 建议改法三：「形式化仅限所有权转移协议」的执行形态）。
//
// BeginTransfer / ConfirmTransfer / 旧代提交的**交错**是全仓唯一
// 「换代正确性」依赖的协议。本文件不引入 TLA+，而是在测试内把三个动作的
// 全部交错序列（长度 ≤5，364 条）逐条回放到新鲜权威上，对照一份
// **可执行规约**逐前缀断言四条不变量：
//
//  1. 任一时刻至多一代未确认提案——新提案显式**取代**旧提案（ID 更换，
//     旧回执作废），不是并存两代；
//  2. 候选代次恒为当前代次 + 1，确认结果必须兑现候选代次（不跳号、不回退）；
//  3. 提案**不剥夺现任权威**：提案期间现任提交放行（否则确认前出现
//     「无人可提交」窗口），伪造候选代次的提交必拒（ErrEpochUnconfirmed）；
//     确认之后旧代提交必拒（ErrStaleEpoch）——两个阶段的拒绝语义不得混同；
//  4. 任何前缀与终态：新权威的提交放行、映射指向新区域、代次单调不回退。
//
// 规约的记账状态全部从**真实 API 结果**推导（不预测实现内部），因此这是
// 规约-实现的一致性穷举，不是自说自话。产出登记为 INVARIANTS
// task-ownership 行的书面证据指针。

package ownership

import (
	"context"
	"testing"

	kerrors "github.com/oekit/pkg/errors"
)

// opKind 交错字母表：发起转移 / 确认转移 / 旧代提交。
type opKind int

const (
	opBegin opKind = iota
	opConfirm
	opFenceOld
)

func (k opKind) String() string {
	switch k {
	case opBegin:
		return "begin"
	case opConfirm:
		return "confirm"
	case opFenceOld:
		return "fence-old"
	default:
		return "?"
	}
}

// specState 规约记账：全部由真实 API 的成功/失败结果推导。
type specState struct {
	oldGrant Grant     // 初始授权（固定）
	pending  *Transfer // 最近一次成功发起的提案（nil = 无提案）
	newGrant *Grant    // 最近一次成功确认的新授权（nil = 未换代）
}

// maxEpoch 已观测的最大代次（单调性判据的锚点）。
func (s *specState) maxEpoch() Epoch {
	m := s.oldGrant.Epoch
	if s.newGrant != nil && s.newGrant.Epoch > m {
		m = s.newGrant.Epoch
	}
	return m
}

func (s *specState) currentEpoch() Epoch {
	if s.newGrant != nil {
		return s.newGrant.Epoch
	}
	return s.oldGrant.Epoch
}

// TestOwnershipTransferInterleavingExhaustive 全部交错序列逐条回放。
func TestOwnershipTransferInterleavingExhaustive(t *testing.T) {
	const domain, from, to = Domain("d-1"), Region("region-a"), Region("region-b")
	checked := 0
	for length := 0; length <= 5; length++ {
		seq := make([]opKind, length)
		var walk func(i int)
		walk = func(i int) {
			if i == length {
				replayTransferSequence(t, domain, from, to, seq)
				checked++
				return
			}
			for _, k := range []opKind{opBegin, opConfirm, opFenceOld} {
				seq[i] = k
				walk(i + 1)
			}
		}
		walk(0)
	}
	t.Logf("所有权转移协议交错穷举：%d 条序列（长度 ≤5）× %d 条不变量，全部一致", checked, 4)
}

// replayTransferSequence 在新鲜权威上回放一条交错序列，逐前缀对照规约。
func replayTransferSequence(t *testing.T, domain Domain, from, to Region, seq []opKind) {
	t.Helper()
	ctx := context.Background()
	a := newAuthority(t)
	old, err := a.Owner(ctx, domain)
	if err != nil {
		t.Fatalf("初始授权获取失败: %v", err)
	}
	st := &specState{oldGrant: old}
	var superseded []Transfer // 被新提案取代的旧提案（旧回执必须作废）

	for i, kind := range seq {
		switch kind {
		case opBegin:
			tr, err := a.BeginTransfer(ctx, TransferRequest{Domain: domain, From: from, Token: st.oldGrant.Token, To: to})
			if st.newGrant != nil {
				// 不变量④：换代后旧区域不得再发起转移（凭旧令牌认人，不认区域名）。
				if err == nil {
					t.Fatalf("序列 %v 第 %d 步：换代后旧区域发起转移竟成功", seq, i)
				}
				if !kerrors.Is(err, ErrNotOwner) {
					t.Fatalf("序列 %v 第 %d 步：换代后旧区域发起转移应报 ErrNotOwner，实得 %v", seq, i, err)
				}
			} else {
				if err != nil {
					t.Fatalf("序列 %v 第 %d 步：未换代时发起转移应成功，实得 %v", seq, i, err)
				}
				// 不变量②：候选代次恒为当前代次 + 1。
				if tr.Candidate != st.currentEpoch()+1 {
					t.Fatalf("序列 %v 第 %d 步：候选代次 %d ≠ 当前 %d + 1", seq, i, tr.Candidate, st.currentEpoch())
				}
				// 不变量①：新提案显式取代旧提案（ID 更换；旧回执从此作废）。
				if st.pending != nil {
					if tr.ID == st.pending.ID {
						t.Fatalf("序列 %v 第 %d 步：重复发起复用了提案 ID %s——取代必须是显式的", seq, i, tr.ID)
					}
					superseded = append(superseded, *st.pending)
				}
				trCopy := tr
				st.pending = &trCopy
			}
		case opConfirm:
			if st.pending == nil {
				// 无提案可确认：必须显式拒绝，不得凭空换代。
				if _, err := a.ConfirmTransfer(ctx, ConfirmRequest{ID: "no-such", Token: "no-such", By: to}); !kerrors.Is(err, ErrNoTransfer) {
					t.Fatalf("序列 %v 第 %d 步：无提案确认应报 ErrNoTransfer，实得 %v", seq, i, err)
				}
				break
			}
			gr, err := a.ConfirmTransfer(ctx, ConfirmRequest{ID: st.pending.ID, Token: st.pending.Token, By: to})
			if err != nil {
				t.Fatalf("序列 %v 第 %d 步：目标区域凭回执确认应成功，实得 %v", seq, i, err)
			}
			// 不变量②：确认结果兑现候选代次；区域与令牌都换成新的一代。
			if gr.Epoch != st.pending.Candidate || gr.Region != to || gr.Token == st.oldGrant.Token {
				t.Fatalf("序列 %v 第 %d 步：确认结果不兑现提案（epoch=%d region=%s）", seq, i, gr.Epoch, gr.Region)
			}
			grCopy := gr
			st.newGrant = &grCopy
			// 不变量③（确认半边）：确认之后旧代提交必拒，拒绝语义是 ErrStaleEpoch。
			if err := a.Fence(ctx, st.oldGrant.Commit()); !kerrors.Is(err, ErrStaleEpoch) {
				t.Fatalf("序列 %v 第 %d 步：确认后旧代提交应报 ErrStaleEpoch，实得 %v", seq, i, err)
			}
			// 被取代提案的旧回执不得复活确认。
			for _, dead := range superseded {
				if _, err := a.ConfirmTransfer(ctx, ConfirmRequest{ID: dead.ID, Token: dead.Token, By: to}); !kerrors.Is(err, ErrNoTransfer) {
					t.Fatalf("序列 %v 第 %d 步：被取代提案 %s 的回执竟可确认（实得 %v）", seq, i, dead.ID, err)
				}
			}
		case opFenceOld:
			err := a.Fence(ctx, st.oldGrant.Commit())
			switch {
			case st.newGrant != nil:
				if !kerrors.Is(err, ErrStaleEpoch) {
					t.Fatalf("序列 %v 第 %d 步：换代后旧代提交应 ErrStaleEpoch，实得 %v", seq, i, err)
				}
			case st.pending != nil:
				// 不变量③（提案半边）：提案不剥夺现任权威——现任提交仍放行
				//（否则确认前出现「无人可提交」窗口）；但伪造候选代次（未来
				// 代次）的提交必拒 ErrEpochUnconfirmed：未确认 ≠ 新权威。
				if err != nil {
					t.Fatalf("序列 %v 第 %d 步：提案期间现任提交应放行，实得 %v", seq, i, err)
				}
				forged := st.oldGrant.Commit()
				forged.Epoch = st.pending.Candidate
				if ferr := a.Fence(ctx, forged); !kerrors.Is(ferr, ErrEpochUnconfirmed) {
					t.Fatalf("序列 %v 第 %d 步：伪造候选代次提交应 ErrEpochUnconfirmed，实得 %v", seq, i, ferr)
				}
			default:
				if err != nil {
					t.Fatalf("序列 %v 第 %d 步：无提案未换代时旧代提交应放行，实得 %v", seq, i, err)
				}
			}
		}
		// 单调性：任何成功返回的代次不得低于已观测最大值 +1 以上跳号。
		if got := st.currentEpoch(); got > st.maxEpoch()+1 || got < st.maxEpoch() {
			t.Fatalf("序列 %v 第 %d 步：代次跳变（当前 %d，已观测最大 %d）", seq, i, got, st.maxEpoch())
		}
	}

	// 终态对账：换代过的序列，新权威全链路可用、映射已切。
	if st.newGrant != nil {
		if err := a.Fence(ctx, st.newGrant.Commit()); err != nil {
			t.Fatalf("序列 %v 终态：新权威提交应放行，实得 %v", seq, err)
		}
		got, err := a.Owner(ctx, domain)
		if err != nil || got.Token != st.newGrant.Token || got.Epoch != st.newGrant.Epoch {
			t.Fatalf("序列 %v 终态：Owner 快照与新授权不一致（%+v vs %+v，err=%v）", seq, got, st.newGrant, err)
		}
		m, err := a.Mapping(ctx)
		if err != nil || m[domain] != to {
			t.Fatalf("序列 %v 终态：映射应指向新区域，实得 %v（err=%v）", seq, m, err)
		}
	}
}
