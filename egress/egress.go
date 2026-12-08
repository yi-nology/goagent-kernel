// Package egress 是出口策略声明面与兑现判据的**兼容门面**（核心已于 guardx v0.31.0
// 下沉至 github.com/oagentkit/guardx/sandbox，参见 oagentkit/guardx#233/#234）。
//
// 生命周期: Experimental（v0.33.0 定级；已转纯类型/常量别名门面，计划在下一 minor
// 拆除——详见 docs/MATURITY.md「待废弃」）。
//
// Deprecated: 请直接 import github.com/oagentkit/guardx/sandbox 并使用
// sandbox.EgressSpec / EgressMode / EgressEnforcer / EgressStrength /
// EgressVerifier / EgressVerdict。本包全部导出符号均为编译期同一类型别名，
// 零运行时逻辑，受 architecture-policy.yaml 的 harness-facade-stays-facade 门禁
// 约束不得回胖。
package egress

import "github.com/oagentkit/guardx/sandbox"

type (
	// Mode 出口策略档位（上游 sandbox.EgressMode 别名）。
	Mode = sandbox.EgressMode
	// Enforcer 后端自报出口强制能力接口（上游 sandbox.EgressEnforcer 别名）。
	Enforcer = sandbox.EgressEnforcer
	// Spec 一次执行对出口策略的要求（上游 sandbox.EgressSpec 别名）。
	Spec = sandbox.EgressSpec
	// Strength 出口策略兑现强度四档（上游 sandbox.EgressStrength 别名）。
	Strength = sandbox.EgressStrength
	// Verdict 出口策略兑现结论（上游 sandbox.EgressVerdict 别名）。
	Verdict = sandbox.EgressVerdict
	// EgressVerifier 后端实测出口验证接口（上游 sandbox.EgressVerifier 别名）。
	EgressVerifier = sandbox.EgressVerifier
)

const (
	// ModeUnrestricted 不要求限制（上游 sandbox.EgressUnrestricted 别名）。
	ModeUnrestricted = sandbox.EgressUnrestricted
	// ModeProxy 要求出站经代理（上游 sandbox.EgressProxy 别名）。
	ModeProxy = sandbox.EgressProxy
	// ModeDenied 要求完全禁网（上游 sandbox.EgressDenied 别名）。
	ModeDenied = sandbox.EgressDenied

	// StrengthNotRequired 未要求限制（上游 sandbox.EgressStrengthNotRequired 别名）。
	StrengthNotRequired = sandbox.EgressStrengthNotRequired
	// StrengthAdvisory 建议型兑现（上游 sandbox.EgressStrengthAdvisory 别名）。
	StrengthAdvisory = sandbox.EgressStrengthAdvisory
	// StrengthDeclared 后端自报强制（上游 sandbox.EgressStrengthDeclared 别名）。
	StrengthDeclared = sandbox.EgressStrengthDeclared
	// StrengthEnforced 实测强制（上游 sandbox.EgressStrengthEnforced 别名）。
	StrengthEnforced = sandbox.EgressStrengthEnforced
)
