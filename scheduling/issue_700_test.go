// issue_700_test.go —— 零 TTL 预占的「永不可回收」语义（issue #700）。
//
// 判据（钉住 docs/USAGE.md「零 TTL 判据对照表」与 docs/error-semantics.md 的
// ErrLeaseNotExpired 处置文案——处置文案说「等到期再回收」，但零 TTL 永不到期，
// 只能显式 Release）：
//   - TTL=0 ⇒ 租约 Until 为零值；
//   - Reclaim 恒返 ErrLeaseNotExpired：不论任务租约仍有效还是已失效；
//   - SweepExpired 不把零值 Until 纳入候选 ⇒ 永远扫不到；
//   - 显式 Release 照常归还。
package scheduling

import (
	"context"
	"testing"
	"time"

	"github.com/oekit/pkg/errors"
)

// TestZeroTTLLeaseNeverReclaimable 零 TTL 的预占永不可回收（只能显式 Release）。
func TestZeroTTLLeaseNeverReclaimable(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alive bool
	}{
		{"任务租约仍有效", true},
		{"任务租约已失效", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now, clock := quotaTestClock(t)
			oracle := &fakeOracle{alive: map[string]bool{"t1": tc.alive}}
			store, err := NewMemQuotaStore(map[string]int64{"slot": 4},
				WithQuotaClock(clock), WithQuotaLeaseOracle(oracle))
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()

			lease, err := store.ReserveLease(ctx, QuotaRequest{
				Resource: "slot", Amount: 4, TaskID: "t1", Owner: "worker-1", TTL: 0,
			})
			if err != nil {
				t.Fatalf("ReserveLease(TTL=0): %v", err)
			}
			if !lease.Until.IsZero() {
				t.Fatalf("零 TTL 的租约 Until 应为零值（不限期）, got %v", lease.Until)
			}

			// 时钟推得很远：零 TTL 的预占仍不到期 ⇒ 回收恒被拒。
			*now = now.Add(72 * time.Hour)
			if err := store.Reclaim(ctx, lease); !errors.Is(err, ErrLeaseNotExpired) {
				t.Fatalf("零 TTL 的预占回收应恒为 ErrLeaseNotExpired, got %v", err)
			}
			if got := store.Usage("slot").Used; got != 4 {
				t.Fatalf("被拒的回收不得改账, Used=%d", got)
			}

			// SweepExpired 不扫描零值 Until ⇒ 永远扫不到它。
			n, err := store.SweepExpired(ctx)
			if err != nil {
				t.Fatalf("SweepExpired: %v", err)
			}
			if n != 0 {
				t.Fatalf("零 TTL 的预占不得被 SweepExpired 回收, got %d 条", n)
			}
			if got := store.Usage("slot").Used; got != 4 {
				t.Fatalf("扫描后额度不得变, Used=%d", got)
			}

			// 唯一的归还途径：显式 Release。
			if err := store.Release(ctx, lease); err != nil {
				t.Fatalf("显式 Release 应成功: %v", err)
			}
			if got := store.Usage("slot").Used; got != 0 {
				t.Fatalf("Release 后额度应归零, got %d", got)
			}
		})
	}
}
