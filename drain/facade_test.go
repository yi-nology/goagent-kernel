package drain_test

import (
	"context"
	"testing"
	"time"

	upstream "github.com/oekit/concurrency/drain"

	"github.com/yi-nology/goagent-kernel/drain" //nolint:staticcheck // SA1019: 本文件是 Deprecated 兼容门面的自测
)

// 编译期指针同一性断言：type alias 保证零转换开销、跨包类型完全同一。
var (
	_ *drain.DrainBudget = (*upstream.DrainBudget)(nil)
	_ drain.Turns        = upstream.Turns(nil)
	_ drain.SessionTurns = upstream.SessionTurns(nil)
	_ error              = drain.ErrDeadline
)

// TestFacadeTypeIdentity 钉住本包作为上游 oekit/concurrency/drain 的纯别名门面：
// 全部导出类型与常量均与上游编译期同一类型，无转换开销、零行为漂移。
func TestFacadeTypeIdentity(t *testing.T) {
	if drain.DefaultTimeout != upstream.DefaultTimeout {
		t.Fatal("DefaultTimeout 常量别名应与上游同一值")
	}
	// 转发函数行为冒烟：Budget 负值原样透传（关闭排水的配置语义不归一）。
	if got := drain.Budget(-time.Second); got != upstream.Budget(-time.Second) {
		t.Fatalf("Budget 负值应原样透传，got %v", time.Duration(got))
	}
	if got := time.Duration(drain.Budget(0)); got != time.Duration(upstream.DefaultTimeout) {
		t.Fatalf("Budget(0) 应归缺省，got %v", got)
	}
	if got := drain.ShutdownBudget(-time.Second); got != upstream.DefaultTimeout {
		t.Fatalf("ShutdownBudget(<=0) 应归缺省，got %v", time.Duration(got))
	}
	// DetachCtx：budget>=0 脱钩、budget<0 原样返回——两条都钉。
	ctx := context.Background()
	if drain.DetachCtx(ctx, 0) == ctx {
		t.Fatal("DetachCtx(budget>=0) 应返回脱钩 ctx")
	}
	if drain.DetachCtx(ctx, -1) != ctx {
		t.Fatal("DetachCtx(负值) 应原样返回（未脱钩存量语义）")
	}
}

// fakeTurns 零在途轮的最小能力面（只够把转发路径走通：无在途 ⇒ 收敛循环
// 先试一次即返回，不会挂起）。
type fakeTurns struct{}

func (fakeTurns) Active() int            { return 0 }
func (fakeTurns) CancelAll(error)        {}
func (fakeTurns) ActiveOf(string) int    { return 0 }
func (fakeTurns) CancelOf(string, error) {}

// TestFacadeForwardsDrainAndDrainSession 钉住两条转发函数的执行面：
// Drain（budget<0 短路 / 无在途轮收敛即返）与 DrainSession（空会话标识拒绝 /
// 无在途轮收敛即返）——门面的每条语句就是一句转发，转发目标或参数顺序错了
// 编译得过、语义却错，必须执行到。
func TestFacadeForwardsDrainAndDrainSession(t *testing.T) {
	drain.Drain(context.Background(), fakeTurns{}, -1)              // budget<0：短路，无排水语义
	drain.Drain(context.Background(), fakeTurns{}, 0)               // 无在途轮：先试一次即返回
	drain.DrainSession(context.Background(), fakeTurns{}, "", 0)    // 空会话标识：拒绝不退化
	drain.DrainSession(context.Background(), fakeTurns{}, "s-1", 0) // 无在途轮：立即返回
}
