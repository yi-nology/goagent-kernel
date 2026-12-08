package egress_test

import (
	"testing"

	"github.com/oagentkit/guardx/sandbox"

	"github.com/yi-nology/goagent-kernel/egress" //nolint:staticcheck // SA1019: 本文件是 Deprecated 兼容门面的自测
)

// 编译期指针同一性断言：type alias 保证零转换开销、跨包类型完全同一。
var (
	_ *egress.Spec           = (*sandbox.EgressSpec)(nil)
	_ *egress.Mode           = (*sandbox.EgressMode)(nil)
	_ *egress.Strength       = (*sandbox.EgressStrength)(nil)
	_ *egress.Verdict        = (*sandbox.EgressVerdict)(nil)
	_ *egress.Enforcer       = (*sandbox.EgressEnforcer)(nil)
	_ *egress.EgressVerifier = (*sandbox.EgressVerifier)(nil)
)

// TestFacadeTypeIdentity 钉住本包作为上游 guardx/sandbox 出口声明面的纯别名门面：
// 全部导出类型与常量均与上游编译期同一类型，无转换开销、零行为漂移。
func TestFacadeTypeIdentity(t *testing.T) {
	spec := egress.Spec{
		Mode:  egress.ModeProxy,
		Proxy: "http://127.0.0.1:3128",
	}
	if err := spec.Validate(); err != nil {
		t.Fatalf("合法代理声明不应报错: %v", err)
	}
	env, err := spec.Env(nil)
	if err != nil {
		t.Fatalf("Env 生成失败: %v", err)
	}
	if len(env) == 0 {
		t.Fatal("代理档 Env 不应为空")
	}
	v := egress.Verdict{Mode: egress.ModeProxy, Strength: egress.StrengthAdvisory}
	if v.Strength != sandbox.EgressStrengthAdvisory {
		t.Fatalf("Strength 常量别名应与上游一致，got %v", v.Strength)
	}
}
