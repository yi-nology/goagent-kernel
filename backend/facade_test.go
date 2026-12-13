package backend_test

// 门面自测：别名与上游类型**编译期同一**、哨兵同一、单条转发命中上游同物。
// 判定语义的用例在上游（guardx/backend 的 5 个用例文件整体随迁）。

import (
	"context"
	"testing"

	upstream "github.com/oagentkit/guardx/backend"
	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/backend" //nolint:staticcheck // SA1019: 本文件是 Deprecated 兼容门面的自测
)

func TestFacadeTypesConstsSentinelsAreUpstreamIdentical(t *testing.T) {
	// 类型别名 = 编译期同一类型：上游类型变量接 kernel 侧构造/零值
	//（显式类型断言放在声明上，可推断告警不适用——先声明后赋值）。
	var iso upstream.Isolation
	var job upstream.Job
	var spec upstream.Spec
	var reg *upstream.Registry
	var inl *upstream.Inline
	iso = backend.IsolationContainer
	job = backend.Job{Image: "alpine"}
	spec = backend.Spec{MinIsolation: backend.IsolationProcess}
	reg = &backend.Registry{}
	inl = backend.NewInline()
	_, _, _, _, _ = iso, job, spec, reg, inl

	// 常量与哨兵同一：errors.Is 跨包判定成立（类型同一性红线）。
	if backend.IsolationVM != upstream.IsolationVM || backend.IsolationNone != upstream.IsolationNone {
		t.Fatal("档位常量别名与上游不一致")
	}
	if !errors.Is(backend.ErrNoBackend, upstream.ErrNoBackend) ||
		!errors.Is(backend.ErrSilent, upstream.ErrSilent) ||
		!errors.Is(backend.ErrDuplicateID, upstream.ErrDuplicateID) {
		t.Fatal("哨兵别名与上游不是同一错误")
	}
}

func TestFacadeForwarderAndMethodSurface(t *testing.T) {
	// 单条转发 + 方法面（经别名直用上游方法）：登记簿选择判据经门面与上游一致。
	inl := backend.NewInline()
	if inl.ID() != "inline" || inl.Isolation() != backend.IsolationNone {
		t.Fatalf("转发或方法面漂移：id=%q iso=%v", inl.ID(), inl.Isolation())
	}
	if err := inl.Register("echo", func(ctx context.Context, j backend.Job) (backend.Result, error) {
		return backend.Result{ExitCode: 0}, nil
	}); err != nil {
		t.Fatal(err)
	}

	reg := &backend.Registry{}
	if err := reg.Register(inl); err != nil {
		t.Fatal(err)
	}
	got, err := reg.Resolve(backend.Spec{MinIsolation: backend.IsolationNone})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID() != "inline" {
		t.Fatalf("Resolve 经门面漂移：%q", got.ID())
	}
	// 不满足要求：进程内后端兜不住 container——须是上游同一哨兵。
	if _, err := reg.Resolve(backend.Spec{MinIsolation: backend.IsolationContainer}); !errors.Is(err, backend.ErrNoBackend) {
		t.Fatalf("无满足者须是 ErrNoBackend（实得 %v）", err)
	}
}
