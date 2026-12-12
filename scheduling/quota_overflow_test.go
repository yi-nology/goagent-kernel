package scheduling

// issue #725 的回归用例：配额账本对 int64 溢出零防护。
//
// 巨大单笔占用让 used+n 回绕成负数 ⇒ 上限判定静默通过 ⇒ 账面被写成巨大负数
// ⇒ 此后 Remaining() 变成天文数字，后续任意占用全部通过——配额上限完全失守。
// 合成夹具，不带领域味。

import (
	"context"
	"math"
	"testing"

	"github.com/oekit/pkg/errors"
)

// TestQuotaAcquireHugeAmountRejected 巨大单笔占用必须被拒，且不改账。
//
// 用例形态要点：**先占一点再砸巨额**——回绕只在 used > 0 时发生
// （used=0 时 used+n 不回绕，旧实现恰好也会拒），所以「先占用 50」是
// 本用例能真正区分溢出与不溢出的关键前提。
func TestQuotaAcquireHugeAmountRejected(t *testing.T) {
	q, err := NewQuota(100)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Acquire(50); err != nil {
		t.Fatalf("正常占用应通过: %v", err)
	}
	if err := q.Acquire(math.MaxInt64); !errors.Is(err, ErrQuotaExhausted) {
		t.Fatalf("巨大单笔占用必须被拒（期望 ErrQuotaExhausted），实得 %v", err)
	}
	if got := q.Used(); got != 50 {
		t.Fatalf("被拒的占用不得改账，Used 应仍为 50，实得 %d", got)
	}
	if got := q.Remaining(); got != 50 {
		t.Fatalf("余额应仍为 50，实得 %d", got)
	}
}

// TestQuotaLimitStillEnforcedAfterHugeReject 被拒的巨额不得击穿上限：之后的
// 正常占用仍按原上限判定（回绕形态下账本已成巨大负数 ⇒ 这里会全部通过）。
func TestQuotaLimitStillEnforcedAfterHugeReject(t *testing.T) {
	q, err := NewQuota(100)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Acquire(50); err != nil {
		t.Fatalf("正常占用应通过: %v", err)
	}
	if err := q.Acquire(math.MaxInt64); !errors.Is(err, ErrQuotaExhausted) {
		t.Fatalf("巨额占用必须被拒，实得 %v", err)
	}
	// 账本未被污染：剩余额度仍是 50，上限判定照旧生效
	if err := q.Acquire(50); err != nil {
		t.Fatalf("余额未被污染时上限内的占用应通过: %v", err)
	}
	if err := q.Acquire(1); !errors.Is(err, ErrQuotaExhausted) {
		t.Fatalf("超过上限的占用必须被拒（回绕形态下这里会通过），实得 %v", err)
	}
	if got := q.Used(); got != 100 {
		t.Fatalf("账本应恰好记满 100，实得 %d", got)
	}
}

// TestMemQuotaStoreReserveHugeAmountRejected 内存配额账本同形：巨大单笔预占
// 必须被拒，且账本不变（回绕值不得铸进租约）。
func TestMemQuotaStoreReserveHugeAmountRejected(t *testing.T) {
	store, err := NewMemQuotaStore(map[string]int64{"model-x": 100})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := store.Reserve(ctx, "model-x", 50); err != nil {
		t.Fatalf("正常预占应通过: %v", err)
	}
	if _, err := store.Reserve(ctx, "model-x", math.MaxInt64); !errors.Is(err, ErrQuotaExhausted) {
		t.Fatalf("巨大单笔预占必须被拒（期望 ErrQuotaExhausted），实得 %v", err)
	}
	usage := store.Usage("model-x")
	if usage.Used != 50 {
		t.Fatalf("被拒的预占不得改账，Used 应仍为 50，实得 %d", usage.Used)
	}
	if usage.Limit != 100 {
		t.Fatalf("上限应仍为 100，实得 %d", usage.Limit)
	}
}
