// fault_test.go —— 交接单 TTL 过期后的迟到动作 fail-closed（issue #631）。
//
// 一条时限线管领取与回执两半：过期后的迟到 Take 与迟到 Reply 都必须被
// 显式拒绝（ErrExpired），交接单落 Expired 态可查，且同 Key 重交必须
// 换新一代（代次不复用——迟到者凭代次即可被判为旧持有者）。注入时钟
// 确定性构造，不靠墙钟等待。

package handoff

import (
	"context"
	"testing"
	"time"

	"github.com/oekit/pkg/errors"
)

// TestFaultExpiredTicketLateTakeAndReplyRejected 过期交接单的三个迟到形态：
// 未领取的过期单 → Take 拒；已领取但未回执的过期单 → Reply 拒；
// 重交同 Key → 新一代（严格递增）。
func TestFaultExpiredTicketLateTakeAndReplyRejected(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tick := func() time.Time { return now }
	ledger := NewMemoryLedger(WithLedgerClock(tick))
	desk := NewDesk(ledger, WithClock(tick))

	offer := func(key Key) Ticket {
		t.Helper()
		got, err := desk.Offer(ctx, Ticket{
			Key: key, From: "agent-src", To: "agent-dst",
			Payload: []byte("p"), ReplyTo: "src-inbox", TTL: time.Minute,
		})
		if err != nil {
			t.Fatalf("交接失败: %v", err)
		}
		return got
	}

	// 形态一：未领取的过期单 → 迟到 Take 必拒，单子落 Expired 态可查。
	t1 := offer("task-late-take")
	now = now.Add(2 * time.Minute) // 越过 TTL：领取窗口关闭
	if _, err := desk.Take(ctx, t1.Key, "agent-dst"); !errors.Is(err, ErrExpired) {
		t.Fatalf("过期交接单的迟到 Take 必须 ErrExpired，实得 %v", err)
	}
	snap, err := desk.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var seen bool
	for _, tk := range snap {
		if tk.Key == t1.Key {
			seen = true
			if tk.State != StateExpired {
				t.Fatalf("过期交接单必须落 Expired 态，实得 %s", tk.State)
			}
		}
	}
	if !seen {
		t.Fatal("过期交接单从快照消失——过期是状态，不是删除")
	}

	// 形态二：已领取但未回执的过期单 → 迟到 Reply 必拒（迟到回执被拒，
	// 凭据作废），单子同样落 Expired。
	now = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := offer("task-late-reply")
	handle, err := desk.Take(ctx, t2.Key, "agent-dst")
	if err != nil {
		t.Fatalf("限时内领取应成功: %v", err)
	}
	now = now.Add(2 * time.Minute) // 领取合法、回执迟到
	if err := desk.Reply(ctx, t2.Key, handle.Token, Receipt{
		Status: ReceiptCompleted, Summary: "迟到回执",
	}); !errors.Is(err, ErrExpired) {
		t.Fatalf("过期后的迟到回执必须 ErrExpired，实得 %v", err)
	}

	// 形态三：过期落 Expired 态后重交同 Key → 新一代严格递增（代次不复用——
	// 迟到者凭代次即可被判为旧持有者）。过期是惰性判定：先由一次迟到操作
	// 把单子落到 Expired，重交才是「终态重交 = 新一代」。
	now = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t3 := offer("task-regen")
	h3, err := desk.Take(ctx, t3.Key, "agent-dst")
	if err != nil {
		t.Fatalf("重交单领取应成功: %v", err)
	}
	now = now.Add(2 * time.Minute)
	if err := desk.Reply(ctx, t3.Key, h3.Token, Receipt{
		Status: ReceiptCompleted, Summary: "迟到回执触发过期落态",
	}); !errors.Is(err, ErrExpired) {
		t.Fatalf("迟到回执必须 ErrExpired（同时把单子落到 Expired），实得 %v", err)
	}
	t4, err := desk.Offer(ctx, Ticket{
		Key: t3.Key, From: "agent-src", To: "agent-dst",
		Payload: []byte("p"), ReplyTo: "src-inbox", TTL: time.Minute,
	})
	if err != nil {
		t.Fatalf("过期后重交应成功（终态重交 = 新一代）: %v", err)
	}
	if t4.Generation <= t3.Generation {
		t.Fatalf("重交代次必须严格递增（%d → %d）", t3.Generation, t4.Generation)
	}
	// 旧持有者凭旧令牌回执新一代单：必须被拒（凭据是代内凭据）。
	if err := desk.Reply(ctx, t3.Key, h3.Token, Receipt{
		Status: ReceiptCompleted, Summary: "旧持有者冒充新单回执",
	}); err == nil {
		t.Fatal("旧令牌回执新一代单必须被拒")
	}
}
