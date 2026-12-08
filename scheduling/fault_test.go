// fault_test.go —— QuotaStore 宿主实现的**负对照**（issue #634）。
//
// MemQuotaStore 自述「单进程测试与演示用」，真实共享存储由宿主实现；
// 「宿主存储劣化时判据如何失败」此前只有词表描述没有负对照。本文件把
// 两条最常见劣化收成机判负对照：
//
//   - **非原子 Reserve**（读-判-写三步、判定在锁外）：并发预留双双越过
//     上限——超卖必须被判定口径点名（quota_memory 包头的头号实现义务）；
//   - **漏判过期的回收**（SweepExpired 对到期租约视而不见）：额度被死者
//     永久占用——回收判据必须点名「到期租约未回收、账目未释放」。
//
// 判定口径收成纯函数（judgeXxx，判据只有一份）：参考实现必须通过、
// 劣化替身必须被打红。两个替身都是**确定性构造**（窗口钩子 / 注入时钟），
// 不靠时序去撞（issue #465 一族的教训：偶发红守不住任何东西）。

package scheduling

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oekit/concurrency/async"
)

// judgeConcurrentReserve 并发预留的判定口径：恰好一个赢家，且终账不超上限。
// 返回违规描述（空串 = 通过）。
func judgeConcurrentReserve(winners int, used, limit int64) string {
	switch {
	case winners != 1:
		return fmt.Sprintf("并发 Reserve 必须恰好一个赢家（limit=%d），实得 %d 个", limit, winners)
	case used > limit:
		return fmt.Sprintf("终账 %d 超过上限 %d——超卖", used, limit)
	}
	return ""
}

// TestFaultQuotaReserveAtomicityReferencePasses 参考实现过判定：
// 100 轮并发 Reserve（limit=1）每轮恰好一胜、账目不超上限。
// （TestMemQuotaStoreNoOversell 钉实现行为；本用例钉**判定口径**对参考实现放行。）
func TestFaultQuotaReserveAtomicityReferencePasses(t *testing.T) {
	ctx := context.Background()
	for round := range 100 {
		store, err := NewMemQuotaStore(map[string]int64{"r": 1})
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for range 2 {
			wg.Add(1)
			async.GoSafe(func() {
				defer wg.Done()
				_, err := store.ReserveLease(ctx, QuotaRequest{Resource: "r", Amount: 1, Owner: "racer"})
				errs <- err
			})
		}
		wg.Wait()
		close(errs)
		winners := 0
		for err := range errs {
			if err == nil {
				winners++
			}
		}
		if v := judgeConcurrentReserve(winners, store.Usage("r").Used, 1); v != "" {
			t.Fatalf("第 %d 轮参考实现被判违规: %s", round, v)
		}
	}
}

// nonAtomicQuotaStore 非原子 Reserve 的劣化替身：判定与写账之间留一个
// 确定性窗口（window 钩子在「判定通过」之后、「写账」之前调用）。
// 判定窗口不持锁——这正是劣化形态本身。
type nonAtomicQuotaStore struct {
	mu     sync.Mutex
	limits map[string]int64
	used   map[string]int64
	seq    int
	window func() // nil = 无窗口
}

func (s *nonAtomicQuotaStore) ReserveLease(_ context.Context, req QuotaRequest) (QuotaLease, error) {
	s.mu.Lock()
	limit, used := s.limits[req.Resource], s.used[req.Resource]
	s.mu.Unlock() // 判定在锁外——窗口由此打开
	if used+req.Amount > limit {
		return QuotaLease{}, ErrQuotaExhausted
	}
	if s.window != nil {
		s.window()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	lease := QuotaLease{Resource: req.Resource, Amount: req.Amount,
		Token: fmt.Sprintf("q-%d", s.seq), TaskID: req.TaskID, Owner: req.Owner}
	s.used[req.Resource] += req.Amount
	return lease, nil
}

func (s *nonAtomicQuotaStore) Release(_ context.Context, lease QuotaLease) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.used[lease.Resource] -= lease.Amount
	return nil
}

func (s *nonAtomicQuotaStore) Reserve(ctx context.Context, resource string, n int64) (QuotaLease, error) {
	return s.ReserveLease(ctx, QuotaRequest{Resource: resource, Amount: n})
}

func (s *nonAtomicQuotaStore) Reclaim(context.Context, QuotaLease) error { return ErrLeaseNotExpired }

func (s *nonAtomicQuotaStore) SweepExpired(context.Context) (int, error) { return 0, nil }

func (s *nonAtomicQuotaStore) Usage(resource string) QuotaUsage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return QuotaUsage{Resource: resource, Limit: s.limits[resource], Used: s.used[resource]}
}

// TestFaultQuotaNonAtomicReserveOversellJudged 劣化替身必须被打红：
// A 在判定窗口内挂起，B 完整走完 → 双双成功、used=2>limit=1，
// 判定口径必须点名超卖。确定性构造（窗口钩子），不靠时序去撞。
func TestFaultQuotaNonAtomicReserveOversellJudged(t *testing.T) {
	ctx := context.Background()
	st := &nonAtomicQuotaStore{
		limits: map[string]int64{"r": 1},
		used:   map[string]int64{"r": 0},
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	var armed atomic.Bool
	st.window = func() {
		if armed.CompareAndSwap(false, true) { // 只有第一次进入窗口（A）
			close(entered)
			<-release
		}
	}
	var wg sync.WaitGroup
	wg.Add(1)
	var errA error
	async.GoSafe(func() {
		defer wg.Done()
		_, errA = st.ReserveLease(ctx, QuotaRequest{Resource: "r", Amount: 1, Owner: "A"})
	})
	<-entered                                                                           // A 卡在判定窗口里
	_, errB := st.ReserveLease(ctx, QuotaRequest{Resource: "r", Amount: 1, Owner: "B"}) // B 走完全程
	close(release)                                                                      // 放行 A 写账
	wg.Wait()

	winners := 0
	if errA == nil {
		winners++
	}
	if errB == nil {
		winners++
	}
	v := judgeConcurrentReserve(winners, st.Usage("r").Used, 1)
	if v == "" {
		t.Fatalf("非原子 Reserve 的超卖未被判定打红（winners=%d, used=%d）——判定口径没有牙齿",
			winners, st.Usage("r").Used)
	}
	t.Logf("非原子预留命中判定：%s", v)
}

// judgeExpiryReclaimed 到期回收的判定口径：到期租约必须被回收、账目必须释放。
// 返回违规描述（空串 = 通过）。
func judgeExpiryReclaimed(expiredLeases, reclaimed int, usedBefore, usedAfter int64) string {
	switch {
	case reclaimed < expiredLeases:
		return fmt.Sprintf("漏判过期：%d 条到期租约只回收了 %d 条——死者的额度被永久占用", expiredLeases, reclaimed)
	case usedAfter >= usedBefore:
		return fmt.Sprintf("回收后账目未释放（%d → %d）——回收没记账", usedBefore, usedAfter)
	}
	return ""
}

// blindSweepStore 漏判过期的劣化替身：SweepExpired 对到期租约视而不见。
type blindSweepStore struct {
	*MemQuotaStore
}

func (s *blindSweepStore) SweepExpired(context.Context) (int, error) { return 0, nil }

// TestFaultQuotaBlindSweepMissedExpiryJudged 劣化替身必须被打红：
// 同一场景（TTL 过期 + 任务租约已死）参考实现回收 1 条、账目清零；
// 漏判替身回收 0 条、账目原样——判定口径必须点名。
func TestFaultQuotaBlindSweepMissedExpiryJudged(t *testing.T) {
	// expiredFixture 一条到期未回收的预占：TTL 一分钟、注入时钟已推过、任务租约已死。
	expiredFixture := func(t *testing.T) *MemQuotaStore {
		t.Helper()
		now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		oracle := &fakeOracle{alive: map[string]bool{"t1": false}} // 任务租约已死
		store, err := NewMemQuotaStore(map[string]int64{"slot": 4},
			WithQuotaClock(func() time.Time { return now }), WithQuotaLeaseOracle(oracle))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.ReserveLease(context.Background(),
			QuotaRequest{Resource: "slot", Amount: 2, TaskID: "t1", Owner: "dead-worker", TTL: time.Minute}); err != nil {
			t.Fatal(err)
		}
		now = now.Add(2 * time.Minute) // 越过 TTL：租约到期
		return store
	}

	// 参考实现：回收 1 条、账目 2→0，判定放行。
	store := expiredFixture(t)
	usedBefore := store.Usage("slot").Used
	reclaimed, err := store.SweepExpired(context.Background())
	if err != nil {
		t.Fatalf("参考实现回收失败: %v", err)
	}
	if v := judgeExpiryReclaimed(1, reclaimed, usedBefore, store.Usage("slot").Used); v != "" {
		t.Fatalf("参考实现被判违规: %s", v)
	}

	// 漏判替身：同场景回收 0 条、账目原样——判定必须打红。
	blinded := &blindSweepStore{MemQuotaStore: expiredFixture(t)}
	usedBefore = blinded.Usage("slot").Used
	reclaimed, err = blinded.SweepExpired(context.Background())
	if err != nil {
		t.Fatalf("漏判替身回收失败: %v", err)
	}
	v := judgeExpiryReclaimed(1, reclaimed, usedBefore, blinded.Usage("slot").Used)
	if v == "" {
		t.Fatal("漏判过期的回收未被判定打红——判定口径没有牙齿")
	}
	t.Logf("漏判回收命中判定：%s", v)
}
