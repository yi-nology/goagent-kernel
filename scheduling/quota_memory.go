// quota_memory.go —— QuotaStore 的进程内参考实现（单进程测试与演示用）。
//
// 从 quota_store.go 按「存储中立契约 vs 进程内参考实现」拆出：宿主实现
// 跨进程 QuotaStore（Redis Lua / PostgreSQL / etcd）只需对照 quota_store.go，
// 不必翻过内存实现。
package scheduling

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/oekit/pkg/errors"
)

// QuotaStoreOption MemQuotaStore 的装配项。
type QuotaStoreOption func(*MemQuotaStore)

// WithQuotaClock 注入存储时钟（到期判定按它；缺省 time.Now）。
// # 接缝契约（issue #369）
// @seam: no-reentry no-blocking panic-caller
//
// 不得重入（回调内不再触发读时钟的写路径；只读回查安全——时钟在 m.mu 外调用，issue #366）、
// 不得阻塞（每次到期判定前调用，必须立即返回）、panic 由调用方兜（内核不 recover）。
func WithQuotaClock(clock func() time.Time) QuotaStoreOption {
	return func(m *MemQuotaStore) {
		if clock != nil {
			m.clock = clock
		}
	}
}

// WithQuotaLeaseOracle 注入任务租约判定面（Reclaim 的归属判据）。
func WithQuotaLeaseOracle(o TaskLeaseOracle) QuotaStoreOption {
	return func(m *MemQuotaStore) {
		if o != nil {
			m.oracle = o
		}
	}
}

// MemQuotaStore QuotaStore 的进程内参考实现。经 NewMemQuotaStore 构造；
// 并发安全；只在单进程内成立（见包注释的边界声明）。
type MemQuotaStore struct {
	mu sync.Mutex

	clock  func() time.Time
	oracle TaskLeaseOracle

	limits map[string]int64
	used   map[string]int64
	leases map[string]QuotaLease // token → 预占记录（归还的真相）
	seq    uint64                // 令牌铸造序号（参考实现不承诺随机性）
}

// NewMemQuotaStore 构造参考实现：limits 是资源键 → 上限。
//
// 上限为负、资源键为空 ⇒ ErrInvalidConfig（装配期错误，不静默接受）。
// 未登记的资源按 0 上限处理（fail-closed：没有预算是拒绝，不是不限）。
func NewMemQuotaStore(limits map[string]int64, opts ...QuotaStoreOption) (*MemQuotaStore, error) {
	cp := make(map[string]int64, len(limits))
	for resource, limit := range limits {
		if resource == "" {
			return nil, errors.Wrap(ErrInvalidConfig, "scheduling: 配额资源键不能为空")
		}
		if limit < 0 {
			return nil, errors.Wrap(ErrInvalidConfig,
				"scheduling: 配额上限必须 ≥ 0（资源 "+resource+" 实得 "+strconv.FormatInt(limit, 10)+"）")
		}
		cp[resource] = limit
	}
	m := &MemQuotaStore{
		clock:  time.Now,
		limits: cp,
		used:   make(map[string]int64, len(cp)),
		leases: make(map[string]QuotaLease),
	}
	for _, o := range opts {
		o(m)
	}
	return m, nil
}

// now 存储侧当前时刻。**必须在 m.mu 之外调用**：clock 是宿主回调，持锁调用
// 会让回调回查本包时二次抢锁（sync.Mutex 不可重入）⇒ 永久死锁（issue #366）。
func (m *MemQuotaStore) now() time.Time { return m.clock() }

// Reserve 原子预占（整单：余额不足一个都不占）。
func (m *MemQuotaStore) Reserve(ctx context.Context, resource string, n int64) (QuotaLease, error) {
	return m.ReserveLease(ctx, QuotaRequest{Resource: resource, Amount: n})
}

// ReserveLease 带归属与有效期的原子预占。
func (m *MemQuotaStore) ReserveLease(_ context.Context, req QuotaRequest) (QuotaLease, error) {
	if req.Resource == "" {
		return QuotaLease{}, errors.Wrap(ErrInvalidConfig, "scheduling: 配额资源键不能为空")
	}
	if req.Amount <= 0 {
		return QuotaLease{}, errors.Wrap(ErrInvalidConfig,
			"scheduling: 占用量必须为正（实得 "+strconv.FormatInt(req.Amount, 10)+"）")
	}
	if req.TTL < 0 {
		return QuotaLease{}, errors.Wrap(ErrInvalidConfig, "scheduling: 预占有效期不能为负")
	}
	var until time.Time
	if req.TTL > 0 {
		until = m.now().Add(req.TTL)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	limit := m.limits[req.Resource] // 未登记 = 0（fail-closed）
	used := m.used[req.Resource]
	// 余额判定用**不溢出的等价形式**：Amount > limit-used，而不是 used+Amount > limit。
	// 大额单笔占用会让后者回绕成负数 ⇒ 判假 ⇒ 整单放行，账面被写成巨大负数，
	// 此后配额上限完全失守（issue #725）。不变量 used ∈ [0, limit] ⇒ 这条减法
	// 不溢出；used 越界时（limit-used 为负）条件恒真 ⇒ fail-closed 拒绝。
	if req.Amount > limit-used {
		return QuotaLease{}, errors.Wrap(ErrQuotaExhausted,
			"scheduling: 资源 "+req.Resource+" 需要 "+strconv.FormatInt(req.Amount, 10)+
				"，剩余 "+strconv.FormatInt(max(0, limit-used), 10)+
				"，上限 "+strconv.FormatInt(limit, 10))
	}
	m.seq++
	lease := QuotaLease{
		Resource: req.Resource,
		Amount:   req.Amount,
		Token:    "quota-" + strconv.FormatUint(m.seq, 10),
		TaskID:   req.TaskID,
		Owner:    req.Owner,
		Until:    until,
	}
	m.used[req.Resource] = used + req.Amount
	m.leases[lease.Token] = lease
	return lease, nil
}

// Release 凭令牌全额归还（字段以存储记录为准；未知/重复令牌报
// ErrOverRelease，且不改账）。
func (m *MemQuotaStore) Release(_ context.Context, lease QuotaLease) error {
	if lease.Token == "" {
		return errors.Wrap(ErrInvalidConfig, "scheduling: 配额释放缺租约令牌")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	stored, ok := m.leases[lease.Token]
	if !ok {
		return errors.Wrap(ErrOverRelease,
			"scheduling: 租约令牌未知或已归还/已回收（账不平：重复释放会把余额虚增）")
	}
	m.dropLocked(stored)
	return nil
}

// Reclaim 回收悬挂预占（issue #267）。判据三条，缺一不可：
//
//   - 预占已到期（Until 非零且不晚于存储当前时刻）；
//   - 关联任务（TaskID 非空时）经 TaskLeaseOracle 确认租约**已失效**；
//     任务租约仍有效 ⇒ ErrLeaseStillHeld（旧任务可能还在真跑）；
//   - 未注入 Oracle 且租约带 TaskID ⇒ ErrNoLeaseOracle（判不了就拒绝）。
//
// 宿主判定面（Oracle）与存储时钟都在存储锁**外**调用（issue #316/#366）。
func (m *MemQuotaStore) Reclaim(ctx context.Context, lease QuotaLease) error {
	if lease.Token == "" {
		return errors.Wrap(ErrInvalidConfig, "scheduling: 配额回收缺租约令牌")
	}
	m.mu.Lock()
	stored, ok := m.leases[lease.Token]
	oracle := m.oracle
	m.mu.Unlock()
	if !ok {
		return errors.Wrap(ErrOverRelease, "scheduling: 租约令牌未知或已归还/已回收")
	}
	now := m.now()
	if stored.Until.IsZero() || now.Before(stored.Until) {
		return errors.Wrap(ErrLeaseNotExpired,
			"scheduling: 预占尚未到期，不得回收（Worker 可能还在真跑）")
	}
	taskID := stored.TaskID

	if taskID != "" {
		if oracle == nil {
			return errors.Wrap(ErrNoLeaseOracle,
				"scheduling: 预占关联任务 "+taskID+" 但未注入任务租约判定面")
		}
		alive, err := oracle.TaskLeaseAlive(ctx, taskID)
		if err != nil {
			return errors.Wrap(err, "scheduling: 任务租约存活判定失败（不回收）")
		}
		if alive {
			return errors.Wrap(ErrLeaseStillHeld,
				"scheduling: 任务 "+taskID+" 的租约仍有效，不得回收配额")
		}
	}

	// 判定期间别人可能已 Release/Reclaim：以存储记录为准，二次确认。
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.leases[lease.Token]
	if !ok {
		return errors.Wrap(ErrOverRelease, "scheduling: 租约在判定期间已被归还或回收")
	}
	m.dropLocked(cur)
	return nil
}

// SweepExpired 扫描全部到期预占并逐条按 Reclaim 判据回收。
//
// 租约仍有效/未到期/已被归还的条目跳过（不计数）；判定面故障向上传播
// （Reconciler 需要知道这轮没扫干净）。
func (m *MemQuotaStore) SweepExpired(ctx context.Context) (int, error) {
	now := m.now() // 锁外取时钟（issue #366）
	m.mu.Lock()
	candidates := make([]QuotaLease, 0, len(m.leases))
	for _, lease := range m.leases {
		if !lease.Until.IsZero() && !now.Before(lease.Until) {
			candidates = append(candidates, lease)
		}
	}
	m.mu.Unlock()

	reclaimed := 0
	for _, lease := range candidates {
		err := m.Reclaim(ctx, lease)
		switch {
		case err == nil:
			reclaimed++
		case errors.Is(err, ErrLeaseStillHeld),
			errors.Is(err, ErrLeaseNotExpired),
			errors.Is(err, ErrOverRelease):
			// 不满足回收条件或已被别的路径处理：不是扫描失败。
		default:
			return reclaimed, err
		}
	}
	return reclaimed, nil
}

// dropLocked 删除预占记录并归还用量（持锁调用）。
func (m *MemQuotaStore) dropLocked(stored QuotaLease) {
	delete(m.leases, stored.Token)
	m.used[stored.Resource] -= stored.Amount
	if m.used[stored.Resource] < 0 {
		// 防御性归零：参考实现里不可能发生（只有本锁内的 Reserve 加账），
		// 真发生了说明代码被改坏——不让它静默变成负余额。
		m.used[stored.Resource] = 0
	}
}

// Usage 取一个资源账本的当前账目（观测与测试用；未登记资源返回
// Limit=0, Used=0）。无锁外借 map，快照值与 Reserve/Release 同刻一致。
func (m *MemQuotaStore) Usage(resource string) QuotaUsage {
	m.mu.Lock()
	defer m.mu.Unlock()
	return QuotaUsage{Resource: resource, Limit: m.limits[resource], Used: m.used[resource]}
}

// 编译期契约断言。
var _ QuotaStore = (*MemQuotaStore)(nil)
