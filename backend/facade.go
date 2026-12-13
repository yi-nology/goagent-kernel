// Package backend 是任务式执行后端契约面的**兼容门面**
// （核心已于 oagentkit/guardx v0.34.0 上抛至 github.com/oagentkit/guardx/backend，
// 参见 guardx#254 / kernel#658）。
//
// 生命周期: Experimental（v0.35.0 定级；已转纯类型/常量别名门面）。
//
// 拆除窗口（2026-12-13 owner 拍板，kernel#752）：**1 个 minor**——本门面自
// kernel v0.100.0 起存续（PR #744 转兼容门面），保留至 **v0.101.0 拆除**。
// 依据：goagent-runtime 44 文件改指上游已合入（PR #241）⇒ 本门面**零外部
// 消费方**，只剩仓内自用 ⇒ 再多留一个 minor 只增维护面。
// 消费方请直接 import github.com/oagentkit/guardx/backend，不要新增对本包的依赖。
//
// Deprecated: 请直接 import github.com/oagentkit/guardx/backend 并使用
// backend.Isolation / Mount / Job / Result / Backend / Capable / EgressEnforcer /
// Spec / Handler / Inline / Registry / NewInline 与全部哨兵
// （ErrNotSatisfied / ErrNoBackend / ErrBadSpec / ErrSilent / ErrUnknownProgram /
// ErrDuplicateID / ErrBadBackend）。
// 本包导出符号均为编译期同一类型/常量/变量别名或单条上游转发，零运行时逻辑，
// 受 architecture-policy.yaml 的 harness-facade-stays-facade 门禁约束不得回胖。
//
// 上抛理由（kernel#658 修正）：backend 的 prod 依赖仅 guardx/sandbox +
// oekit/pkg/errors——零新依赖，迁入 guardx 不触碰其 first-party-dep 门禁；
// Isolation 轴与 sandbox.Level 同仓，「轴合并」的治本路径随之成立。
package backend

import (
	backend "github.com/oagentkit/guardx/backend"
)

type (
	// Isolation 任务式执行的隔离轴（上游别名；方法随别名免费可用）。
	Isolation = backend.Isolation
	// Mount 一次挂载声明（上游别名）。
	Mount = backend.Mount
	// Job 一次任务式执行的请求（上游别名）。
	Job = backend.Job
	// Result 一次任务式执行的结果（上游别名）。
	Result = backend.Result
	// Backend 一个任务式执行后端（上游别名）。
	Backend = backend.Backend
	// Capable 可选能力面：后端声明能兜住哪组预算（上游别名）。
	Capable = backend.Capable
	// EgressEnforcer 可选能力面：后端声明能强制哪档出站（上游别名）。
	EgressEnforcer = backend.EgressEnforcer
	// Spec 一份执行要求（上游别名）。
	Spec = backend.Spec
	// Handler 兜底后端的执行体（上游别名）。
	Handler = backend.Handler
	// Inline 进程内兜底后端（上游别名）。
	Inline = backend.Inline
	// Registry 任务式执行后端的登记簿（上游别名）。
	Registry = backend.Registry
)

const (
	// IsolationNone 无隔离档（上游别名）。
	IsolationNone = backend.IsolationNone
	// IsolationProcess 进程内边界档（上游别名）。
	IsolationProcess = backend.IsolationProcess
	// IsolationContainer 容器边界档（上游别名）。
	IsolationContainer = backend.IsolationContainer
	// IsolationVM 独立内核档（上游别名）。
	IsolationVM = backend.IsolationVM
)

// ErrNotSatisfied 要求未被该后端满足（上游别名）。
var ErrNotSatisfied = backend.ErrNotSatisfied

// ErrNoBackend 没有能满足要求的后端（上游别名）。
var ErrNoBackend = backend.ErrNoBackend

// ErrBadSpec 要求不合法（上游别名）。
var ErrBadSpec = backend.ErrBadSpec

// ErrSilent 后端未声明该能力面——沉默按最弱处理（上游别名）。
var ErrSilent = backend.ErrSilent

// ErrUnknownProgram 兜底后端没有登记这个名字的处理函数（上游别名）。
var ErrUnknownProgram = backend.ErrUnknownProgram

// ErrDuplicateID 后端 ID 重复登记（上游别名）。
var ErrDuplicateID = backend.ErrDuplicateID

// ErrBadBackend 后端不合法（上游别名）。
var ErrBadBackend = backend.ErrBadBackend

// NewInline 构造进程内兜底后端（上游单条转发）。
func NewInline() *Inline { return backend.NewInline() }
