// fault_test.go —— 所有权协议的故障注入形态（issue #631）。
//
// 两阶段转移的三处「旧区域抢跑」各有可判拒绝，注入的就是协议在换代边界
// 两侧的时序位置：确认前抢按候选代次提交（ErrEpochUnconfirmed）、确认后
// 旧代提交（ErrStaleEpoch）、提案期间伪造未来代次冒充新权威（同前）。
// 判定函数已存在（Judge），本文件把它们搬进 fault-injection 层命名，
// 使 ownership 的注入形态可被 make fault-injection 独立执行与登记。

package ownership

import (
	"context"
	"testing"

	kerrors "github.com/oekit/pkg/errors"
)

// TestFaultCandidateEpochCommitRejectedBeforeConfirm 旧区域在确认前抢提交：
// 提案不剥夺现任权威（现任提交放行——确认前不能出现「无人可提交」窗口），
// 但**候选代次**（伪造的未来代次）提交必拒——未确认 ≠ 新权威；确认落定后
// 同一份旧代提交立即转 StaleEpoch（两个阶段的拒绝语义不得混同：前者等
// 确认/回滚，后者回滚无门）。
func TestFaultCandidateEpochCommitRejectedBeforeConfirm(t *testing.T) {
	ctx := context.Background()
	a := newAuthority(t)

	grantA, err := a.Owner(ctx, "d-1")
	if err != nil {
		t.Fatal(err)
	}
	tr, err := a.BeginTransfer(ctx, TransferRequest{
		Domain: "d-1", From: "region-a", Token: grantA.Token, To: "region-b",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 抢跑形态一：现任提交在提案期间放行（不剥夺现任权威）。
	if err := a.Fence(ctx, grantA.Commit()); err != nil {
		t.Fatalf("提案期间现任提交应放行: %v", err)
	}
	// 抢跑形态二：旧区域伪造候选代次抢提交——必拒 ErrEpochUnconfirmed。
	forged := grantA.Commit()
	forged.Epoch = tr.Candidate
	if err := a.Fence(ctx, forged); !kerrors.Is(err, ErrEpochUnconfirmed) {
		t.Fatalf("候选代次抢提交必须 ErrEpochUnconfirmed，实得 %v", err)
	}

	// 确认落定：同一份旧代提交的结论立即翻转（ErrStaleEpoch），
	// 候选代次的伪造提交仍拒（代次已兑现，伪造的是「更新的未来」）。
	grantB, err := a.ConfirmTransfer(ctx, ConfirmRequest{ID: tr.ID, Token: tr.Token, By: "region-b"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Fence(ctx, grantA.Commit()); !kerrors.Is(err, ErrStaleEpoch) {
		t.Fatalf("确认后旧代提交必须 ErrStaleEpoch，实得 %v", err)
	}
	after := forged
	after.Epoch = grantB.Epoch + 1
	if err := a.Fence(ctx, after); !kerrors.Is(err, ErrEpochUnconfirmed) {
		t.Fatalf("确认后的伪造未来代次仍必须 ErrEpochUnconfirmed，实得 %v", err)
	}
	if err := a.Fence(ctx, grantB.Commit()); err != nil {
		t.Fatalf("新权威提交应放行: %v", err)
	}
}
