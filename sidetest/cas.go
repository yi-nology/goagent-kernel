// cas.go —— 跨进程进度快照（checkpoint.StoreCAS）的**共享契约测试套件**。
//
// 与 sidetest.go 的副作用闸套件同一范式：宿主实现 StoreCAS 后，把本套件
// 接进自己的测试里跑一遍，违反哪条契约就红在哪一条。硬失败，不静默跳过
// （理由见包注释「为什么是硬失败」）。
//
// # 为什么单独一个入口（不复用 Run）
//
// Run 的 Factory 产 ClockedStore（sideeffect 面 + 可注入时钟）；StoreCAS
// 没有租约/过期语义，不需要时钟——强拉同一个 Factory 类型会逼 CAS 实现
// 陪跑 sideeffect 的整个接口面。两个契约面、两个入口、各自最小。
//
// # 覆盖了什么（每条子测试对应 checkpoint/cas.go 注释里的一个真实失效形态）
//
//  1. load_unknown             无记录 Load → ErrNotFound，不得返回 (零值, nil)
//  2. save_load_roundtrip      Save→Load 逐字段往返（Fields 全键、Done 多重集）
//  3. zero_seq_rejected        Seq==0 必拒（ErrStaleSeq）且不得写入（v0.33.0）
//  4. stale_rejected_unchanged 陈旧写（更低/相同序号）被拒，持久化状态逐字段不变
//  5. slow_write_rejected      慢写回退核心形态：高序号落地后，迟到的低序号必须被拒
//  6. monotonic_progression    升序提交全部成功，Load 恒得最大序号
//  7. concurrent_max_wins      并发交错下，最终持久化状态是最大序号（谁都不能盖掉它）
//  8. version_roundtrip        版本字段逐字保真（Save/Load 往返不丢 SchemaVersion）
//
// 其中 4/5 是本套件存在的根因：幂等挡不住**陈旧覆盖**（两次写键不同、都
// 「合法」），慢写把新恢复点盖回旧状态后不报错，只在下次崩溃时让已完成
// 步骤重跑——所以「被拒」之外必须断言**持久化状态逐字段不变**，只断言
// 返回了错误等于没测（部分写、双写都是实现常犯的错）。
package sidetest

import (
	"context"
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/oekit/concurrency/async"
	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/checkpoint"
)

// 套件用例的状态取值。Snapshot.Status 是透传字符串（内核不解释语义），
// 但取值落在家族状态词表内——按词表门禁口径在本包声明常量（取值同时属
// 多张家族表，引用任何一家都会把套件钉死在那张表的语义上，故本地命名）。
const (
	casStatusCreated = "created"
	casStatusRunning = "running"
	casStatusFailed  = "failed"
)

// CASFactory 构造被测 StoreCAS 实现。每个子测试调用一次，构造一份全新
// 实现（子测试之间不得共享状态）；实现的后台资源由 factory 经 t.Cleanup 清理。
type CASFactory func(t *testing.T) checkpoint.StoreCAS

// RunCAS 跑 StoreCAS 完整契约场景（8 个子测试，任何一个失败即实现违反契约）。
//
// 接入方式与 Run 同型：宿主在自己的 _test.go 里构造实现并调用本套件，
// 参考实现样例见 cas_test.go 的 memCAS（「宿主怎么接」的活样例）。
func RunCAS(t *testing.T, factory CASFactory) {
	t.Helper()

	t.Run("load_unknown", func(t *testing.T) { casLoadUnknown(t, factory) })
	t.Run("save_load_roundtrip", func(t *testing.T) { casSaveLoadRoundtrip(t, factory) })
	t.Run("zero_seq_rejected", func(t *testing.T) { casZeroSeqRejected(t, factory) })
	t.Run("stale_rejected_unchanged", func(t *testing.T) { casStaleRejectedUnchanged(t, factory) })
	t.Run("slow_write_rejected", func(t *testing.T) { casSlowWriteRejected(t, factory) })
	t.Run("monotonic_progression", func(t *testing.T) { casMonotonicProgression(t, factory) })
	t.Run("concurrent_max_wins", func(t *testing.T) { casConcurrentMaxWins(t, factory) })
	t.Run("version_roundtrip", func(t *testing.T) { casVersionRoundtrip(t, factory) })
}

// casLoadUnknown 无记录 Load 必须返回 ErrNotFound——返回 (零值, nil) 会让
// 调用方把「没跑过」当成「跑过且什么都没做」，恢复语义直接错位。
func casLoadUnknown(t *testing.T, factory CASFactory) {
	t.Helper()
	st := factory(t)

	_, err := st.Load(context.Background(), "run-none")
	if !errors.Is(err, checkpoint.ErrNotFound) {
		t.Fatalf("无记录 Load 应返回 ErrNotFound，实得 %v", err)
	}
}

// casSaveLoadRoundtrip Save→Load 必须逐字段保真：Fields 全键、Done 按多重集
// （契约明言 Done「无序要求」，实现不得靠顺序承载语义，套件也就不钉顺序）。
func casSaveLoadRoundtrip(t *testing.T, factory CASFactory) {
	t.Helper()
	st := factory(t)

	want := checkpoint.Snapshot{
		RunID:  "run-roundtrip",
		Seq:    3,
		Status: casStatusRunning,
		Done:   []string{"step-a", "step-b"},
		Fields: map[string]string{"goal": "x", "tenant": "t1"},
	}
	if err := st.SaveIfNewer(context.Background(), want); err != nil {
		t.Fatalf("首写 seq=3 应成功，实得 %v", err)
	}

	got, err := st.Load(context.Background(), want.RunID)
	if err != nil {
		t.Fatalf("写入后 Load 不应失败，实得 %v", err)
	}
	assertSnapshotEqual(t, want, got)
}

// casZeroSeqRejected Seq==0 不是一次真实提交（v0.33.0 起）：必须拒，且
// **不得写入**——否则 seq=0 反而成了唯一能覆盖既有快照的写。
func casZeroSeqRejected(t *testing.T, factory CASFactory) {
	t.Helper()
	st := factory(t)

	err := st.SaveIfNewer(context.Background(), checkpoint.Snapshot{
		RunID: "run-zero", Seq: 0, Status: casStatusCreated,
	})
	if !errors.Is(err, checkpoint.ErrStaleSeq) {
		t.Fatalf("Seq==0 应被拒为 ErrStaleSeq，实得 %v", err)
	}
	if _, err := st.Load(context.Background(), "run-zero"); !errors.Is(err, checkpoint.ErrNotFound) {
		t.Fatalf("Seq==0 被拒后不得写入（Load 应仍 ErrNotFound），实得 %v", err)
	}
}

// casStaleRejectedUnchanged 陈旧写（更低序号、相同序号改内容）都必须被拒，
// 且**持久化状态逐字段不变**——只断言返回错误挡不住「部分写」。
func casStaleRejectedUnchanged(t *testing.T, factory CASFactory) {
	t.Helper()
	st := factory(t)

	ground := checkpoint.Snapshot{
		RunID:  "run-stale",
		Seq:    5,
		Status: casStatusRunning,
		Done:   []string{"step-a"},
		Fields: map[string]string{"goal": "keep"},
	}
	if err := st.SaveIfNewer(context.Background(), ground); err != nil {
		t.Fatalf("首写 seq=5 应成功，实得 %v", err)
	}

	for _, tc := range []struct {
		name string
		snap checkpoint.Snapshot
	}{
		{"更低序号且内容不同", checkpoint.Snapshot{
			RunID: "run-stale", Seq: 3, Status: casStatusCreated,
			Done: nil, Fields: map[string]string{"goal": "stale"},
		}},
		{"相同序号改内容", checkpoint.Snapshot{
			RunID: "run-stale", Seq: 5, Status: casStatusFailed,
			Done: []string{"step-a", "step-b"}, Fields: map[string]string{"goal": "hijack"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := st.SaveIfNewer(context.Background(), tc.snap); !errors.Is(err, checkpoint.ErrStaleSeq) {
				t.Fatalf("%s 应被拒为 ErrStaleSeq，实得 %v", tc.name, err)
			}
			got, err := st.Load(context.Background(), ground.RunID)
			if err != nil {
				t.Fatalf("被拒后 Load 不应失败，实得 %v", err)
			}
			assertSnapshotEqual(t, ground, got)
		})
	}
}

// casSlowWriteRejected 慢写回退的时序形态：seq=7 先落地，拿着旧视图（seq=5）
// 的进程随后落库——必须被拒。这是 cas.go 文件头点名的原始故障。
func casSlowWriteRejected(t *testing.T, factory CASFactory) {
	t.Helper()
	st := factory(t)

	if err := st.SaveIfNewer(context.Background(), checkpoint.Snapshot{
		RunID: "run-slow", Seq: 7, Status: casStatusRunning,
	}); err != nil {
		t.Fatalf("首写 seq=7 应成功，实得 %v", err)
	}
	if err := st.SaveIfNewer(context.Background(), checkpoint.Snapshot{
		RunID: "run-slow", Seq: 5, Status: casStatusRunning,
	}); !errors.Is(err, checkpoint.ErrStaleSeq) {
		t.Fatalf("慢写 seq=5 应被拒为 ErrStaleSeq，实得 %v", err)
	}

	got, err := st.Load(context.Background(), "run-slow")
	if err != nil {
		t.Fatalf("被拒后 Load 不应失败，实得 %v", err)
	}
	if got.Seq != 7 {
		t.Fatalf("慢写被拒后持久化序号应保持 7，实得 %d", got.Seq)
	}
}

// casMonotonicProgression 升序提交是一条 run 的正常推进形态：全部成功，
// Load 恒得最大序号。
func casMonotonicProgression(t *testing.T, factory CASFactory) {
	t.Helper()
	st := factory(t)

	for _, seq := range []uint64{1, 2, 10} {
		if err := st.SaveIfNewer(context.Background(), checkpoint.Snapshot{
			RunID: "run-mono", Seq: seq, Status: casStatusRunning,
		}); err != nil {
			t.Fatalf("升序提交 seq=%d 应成功，实得 %v", seq, err)
		}
	}

	got, err := st.Load(context.Background(), "run-mono")
	if err != nil {
		t.Fatalf("Load 不应失败，实得 %v", err)
	}
	if got.Seq != 10 {
		t.Fatalf("升序提交后持久化序号应为 10，实得 %d", got.Seq)
	}
}

// casConcurrentMaxWins 并发交错下的最终判据：两个进程各持新旧视图同时提交，
// 无论谁先谁后，**最终持久化状态必须是最大序号**——实现靠原子条件更新保证，
// 不靠调用方排队。
func casConcurrentMaxWins(t *testing.T, factory CASFactory) {
	t.Helper()
	st := factory(t)

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	seqs := []uint64{5, 7}
	for i, seq := range seqs {
		wg.Add(1)
		// 套件文件是生产文件：goroutine 走 GoSafeLabeled（panic 收编 + 任务
		// 标签），不裸 go func——与本仓 goroutine 纪律同一口径。
		async.GoSafeLabeled("sidetest.cas_race", func() {
			defer wg.Done()
			<-start
			errs[i] = st.SaveIfNewer(context.Background(), checkpoint.Snapshot{
				RunID: "run-race", Seq: seq, Status: casStatusRunning,
			})
		})
	}
	close(start)
	wg.Wait()

	got, err := st.Load(context.Background(), "run-race")
	if err != nil {
		t.Fatalf("并发提交后 Load 不应失败，实得 %v", err)
	}
	if got.Seq != 7 {
		t.Fatalf("并发交错后持久化序号应为最大值 7（err 序：v5=%v v7=%v），实得 %d",
			errs[0], errs[1], got.Seq)
	}
}

// assertSnapshotEqual 逐字段断言；Done 按多重集（契约不钉顺序），Fields 全键。
// casVersionRoundtrip 版本字段必须逐字保真（issue #687）：存储实现把
// SchemaVersion 丢掉 ⇒ 版本锚失效，旧快照被当新语义读（静默的恢复点错判）。
func casVersionRoundtrip(t *testing.T, factory CASFactory) {
	t.Helper()
	st := factory(t)

	want := checkpoint.Snapshot{
		RunID:         "run-version",
		Seq:           2,
		Status:        casStatusRunning,
		SchemaVersion: 7,
	}
	if err := st.SaveIfNewer(context.Background(), want); err != nil {
		t.Fatalf("写入带版本号的快照应成功，实得 %v", err)
	}
	got, err := st.Load(context.Background(), want.RunID)
	if err != nil {
		t.Fatalf("写入后 Load 不应失败，实得 %v", err)
	}
	if got.SchemaVersion != want.SchemaVersion {
		t.Fatalf("SchemaVersion 必须逐字保真: = %d, want %d", got.SchemaVersion, want.SchemaVersion)
	}
}

func assertSnapshotEqual(t *testing.T, want, got checkpoint.Snapshot) {
	t.Helper()

	if got.RunID != want.RunID {
		t.Errorf("RunID = %q, want %q", got.RunID, want.RunID)
	}
	if got.Seq != want.Seq {
		t.Errorf("Seq = %d, want %d", got.Seq, want.Seq)
	}
	if got.Status != want.Status {
		t.Errorf("Status = %q, want %q", got.Status, want.Status)
	}
	if !slices.Equal(slices.Sorted(slices.Values(want.Done)), slices.Sorted(slices.Values(got.Done))) {
		t.Errorf("Done（多重集）= %v, want %v", got.Done, want.Done)
	}
	if !maps.Equal(want.Fields, got.Fields) {
		t.Errorf("Fields = %v, want %v", got.Fields, want.Fields)
	}
}
