// managed_lease_deadline_test.go —— 持续存储故障下的**本地资格截止**判据
// （P0-B：不依赖「下一拍必然拿到 ErrLeaseLost 回包」这个在持续网络分区下
// 不成立的隐含前提）。
//
// 正对照：续期持续报错 + 本地时钟推过「最近确认 + TTL − margin」
// ⇒ 会话必须主动失格（ctx 取消）。
// 负对照：同样持续报错、时钟未推过截止 ⇒ 不得失格（自愈语义仍在窗口内）。
package worker

import (
	"context"
	"testing"
	"time"

	kerrors "github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/coord"
	"github.com/yi-nology/goagent-kernel/taskboard"
)

// startFlakySession 认领任务后起会话，并立刻注入「存储持续不可达」。
func startFlakySession(t *testing.T, clock *testClock, board *flakyBoard) LeaseSession {
	t.Helper()
	board.Seed(taskboard.Task{ID: "t1", State: taskboard.StateOpen})
	task, err := board.Claim(context.Background(), "t1", "w-a", taskboard.ClaimRequest{TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	session, err := NewLeaseSession(context.Background(), board, task, LeaseSessionConfig{
		TTL:           time.Minute,
		RenewInterval: time.Millisecond * 50,
		Now:           clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	board.failRenew.Store(true) // 认领成功后存储持续不可达
	return session
}

// waitRenewCalls 等 Renew 被调够 want 拍——尺子是**可观测事实**（计数），
// 不是 sleep 窗口；sleep 只是轮询退避（wallclock-ruler 规则豁免的形态）。
func waitRenewCalls(t *testing.T, b *flakyBoard, want int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for b.renewCalls.Load() < want {
		if time.Now().After(deadline) {
			t.Fatalf("等待续期 %d 拍超时（当前 %d 拍）", want, b.renewCalls.Load())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestLeaseSessionLosesWhenStoreUnreachablePastDeadline(t *testing.T) {
	clock := newTestClock()
	board := &flakyBoard{BoardAdapter: newTestBoard(clock)}
	session := startFlakySession(t, clock, board)
	defer func() { _ = session.Close(context.Background()) }()

	// 持续故障若干拍（时钟未动：仍在资格窗口内，不得失格）。
	waitRenewCalls(t, board, 3)
	select {
	case <-session.Context().Done():
		t.Fatal("资格窗口内的一拍失败不得失格（自愈语义）")
	default:
	}

	// 时钟推过「最近确认 + TTL − TTL/10」：存储侧租约早已过期，
	// 必须主动撤销执行资格——不等存储回包。
	clock.Advance(time.Minute)
	select {
	case <-session.Context().Done():
	case <-time.After(2 * time.Second):
		t.Fatal("持续故障超过本地资格截止必须主动失格（不等 ErrLeaseLost 回包）")
	}
	if err := session.AssertOwned(context.Background()); !kerrors.Is(err, taskboard.ErrLeaseLost) {
		t.Fatalf("失格后必须快速失败（ErrLeaseLost 链）：%v", err)
	}
}

// TestLeaseSessionSurvivesTransientFailuresWithinDeadline 负对照：故障但总时长
// 未过资格截止 ⇒ 不失格。
func TestLeaseSessionSurvivesTransientFailuresWithinDeadline(t *testing.T) {
	clock := newTestClock()
	board := &flakyBoard{BoardAdapter: newTestBoard(clock)}
	session := startFlakySession(t, clock, board)
	defer func() { _ = session.Close(context.Background()) }()

	// 故障 ≥3 拍（时钟不动），随后时钟推进 30s（< TTL−margin），继续故障。
	waitRenewCalls(t, board, 3)
	clock.Advance(30 * time.Second)
	waitRenewCalls(t, board, 6)

	select {
	case <-session.Context().Done():
		t.Fatal("未过本地资格截止不得失格")
	default:
	}
}

// hungRenewBoard 模拟持续网络分区下忽略 ctx、永久阻塞的 Renew 实现（issue #614）。
type hungRenewBoard struct {
	*coord.BoardAdapter
	entered chan struct{} // 首次进入 Renew 时关闭，向测试发信号
	release chan struct{} // 测试结束时关闭，释放阻塞协程防泄漏
}

func (b *hungRenewBoard) Renew(context.Context, taskboard.TaskID, string, taskboard.ClaimRequest) (taskboard.Task, error) {
	select {
	case <-b.entered:
	default:
		close(b.entered)
	}
	<-b.release
	return taskboard.Task{}, context.DeadlineExceeded
}

// TestLeaseSessionLosesWhenRenewHangsPastDeadline 反向验证（issue #614）：
// 宿主 Renew 忽略 ctx 永久阻塞 ⇒ 单拍超时到期必须按失败路径进入 pastDeadline
// 判定并主动失格（坏实现 = 无单拍超时时本用例挂死）。
func TestLeaseSessionLosesWhenRenewHangsPastDeadline(t *testing.T) {
	clock := newTestClock()
	inner := newTestBoard(clock)
	inner.Seed(taskboard.Task{ID: "t1", State: taskboard.StateOpen})
	task, err := inner.Claim(context.Background(), "t1", "w-a", taskboard.ClaimRequest{TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	board := &hungRenewBoard{
		BoardAdapter: inner,
		entered:      make(chan struct{}),
		release:      make(chan struct{}),
	}
	defer close(board.release)

	session, err := NewLeaseSession(context.Background(), board, task, LeaseSessionConfig{
		TTL:           time.Minute,
		RenewInterval: 20 * time.Millisecond,
		RenewTimeout:  20 * time.Millisecond,
		Now:           clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()

	// 等 Renew 真正进入阻塞点（可观测事实），随后推进本地时钟越过资格截止。
	select {
	case <-board.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("等待首次挂死 Renew 启动超时")
	}
	clock.Advance(time.Minute)

	select {
	case <-session.Context().Done():
	case <-time.After(2 * time.Second):
		t.Fatal("Renew 忽略 ctx 挂死且超过本地资格截止，会话必须主动失格")
	}
	if err := session.AssertOwned(context.Background()); !kerrors.Is(err, taskboard.ErrLeaseLost) {
		t.Fatalf("失格后 AssertOwned 必须快速返回 ErrLeaseLost 链：%v", err)
	}
}

// TestLeaseSessionCloseBoundsWaitWhenRenewHangs 反向验证（issue #614）：
// Renew 忽略 ctx 挂死时，带期限的 Close 必须在期限内返回而非永久挂死；
// 同时验证 done 未关时 Close 严格尊重调用方 ctx 上界并返回 ctx.Err()。
func TestLeaseSessionCloseBoundsWaitWhenRenewHangs(t *testing.T) {
	clock := newTestClock()
	inner := newTestBoard(clock)
	inner.Seed(taskboard.Task{ID: "t1", State: taskboard.StateOpen})
	task, err := inner.Claim(context.Background(), "t1", "w-a", taskboard.ClaimRequest{TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	board := &hungRenewBoard{
		BoardAdapter: inner,
		entered:      make(chan struct{}),
		release:      make(chan struct{}),
	}
	defer close(board.release)

	session, err := NewLeaseSession(context.Background(), board, task, LeaseSessionConfig{
		TTL:           time.Minute,
		RenewInterval: 20 * time.Millisecond,
		RenewTimeout:  5 * time.Second, // 远大于 Close 期限，确保测试走 Close 收口路径
		Now:           clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-board.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("等待挂死 Renew 启动超时")
	}

	closeCtx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- session.Close(closeCtx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Renew 挂死时 renewLoop 应响应 ctx 退出使 Close 成功返回，got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close 在挂死 Renew 下永久阻塞")
	}

	// 直接验证 Close 在 done 未关闭时遵守调用方 ctx 截止并返回 DeadlineExceeded。
	stalled := &leaseSession{
		cancel: func() {},
		done:   make(chan struct{}),
	}
	boundCtx, boundCancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer boundCancel()
	if err := stalled.Close(boundCtx); !kerrors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("done 未关闭时 Close 必须遵守 ctx 上界返回 DeadlineExceeded，got %v", err)
	}
}

func TestNewLeaseSessionRejectsNegativeRenewTimeout(t *testing.T) {
	clock := newTestClock()
	board := newTestBoard(clock)
	board.Seed(taskboard.Task{ID: "t1", State: taskboard.StateOpen})
	task, err := board.Claim(context.Background(), "t1", "w-a", taskboard.ClaimRequest{TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewLeaseSession(context.Background(), board, task, LeaseSessionConfig{
		TTL:          time.Minute,
		RenewTimeout: -time.Millisecond,
	}); !kerrors.Is(err, ErrInvalidConfig) {
		t.Fatalf("负 RenewTimeout 应报 ErrInvalidConfig，got %v", err)
	}
}
