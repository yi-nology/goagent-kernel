// Package tooldisclose 是渐进式工具披露 + 执行门禁的**兼容门面**
// （核心已于 oagentkit/toolgate v0.19.0 上抛至 github.com/oagentkit/toolgate/tooldisclose，
// 参见 toolgate#189/#190 / kernel#660）。
//
// 生命周期: Stable（v0.33.0 定级；已转纯别名/单条转发门面，计划在下一 minor
// 拆除——上游包初值 Experimental 但判据面按 kernel 侧 Stable 冻结纪律对待，
// 详见上游包注释）。
//
// Deprecated: 请直接 import github.com/oagentkit/toolgate/tooldisclose 并使用
// tooldisclose.Catalog / Gate / Tool / Schema / Exposure / SearchResult / Match /
// Param / GateError / NewCatalog / NewCatalogWithLimit / NewGate / SignatureOf /
// Stage / Retryable / Guidance / Placeholder / PlaceholderDescription /
// MergeLoaded / Degenerate 与全部哨兵常量。
// 本包导出符号均为编译期同一类型/常量别名或单条上游转发，零运行时逻辑，
// 受 architecture-policy.yaml 的 harness-facade-stays-facade 门禁约束不得回胖。
package tooldisclose

import (
	"github.com/oagentkit/guardx/invoke"
	"github.com/oagentkit/toolgate/tooldisclose"
)

type (
	// Catalog 工具目录 + 已加载集（上游别名；全部方法随别名免费可用）。
	Catalog = tooldisclose.Catalog
	// Exposure 一次披露投给模型的工具面（上游别名）。
	Exposure = tooldisclose.Exposure
	// Gate 工具执行门禁（上游别名）。
	Gate = tooldisclose.Gate
	// GateError 门禁拒绝错误（上游别名；Retryable/Guidance 两面俱在）。
	GateError = tooldisclose.GateError
	// Match 一次检索命中（上游别名）。
	Match = tooldisclose.Match
	// Param 单个参数的披露面（上游别名）。
	Param = tooldisclose.Param
	// Schema 工具 schema（上游别名）。
	Schema = tooldisclose.Schema
	// SearchResult 带截断统计的检索结果（上游别名）。
	SearchResult = tooldisclose.SearchResult
	// Tool 工具完整定义（上游别名）。
	Tool = tooldisclose.Tool
)

const (
	// DegenerateType 退化 schema 的顶层类型标记（上游别名）。
	DegenerateType = tooldisclose.DegenerateType
	// DefaultSearchLimit 检索默认上限（上游别名）。
	DefaultSearchLimit = tooldisclose.DefaultSearchLimit
	// MaxDescriptionLen 工具描述字符上限（上游别名）。
	MaxDescriptionLen = tooldisclose.MaxDescriptionLen
	// MaxParamDescriptionLen 参数描述字符上限（上游别名）。
	MaxParamDescriptionLen = tooldisclose.MaxParamDescriptionLen
	// MaxSchemaBytes 单工具 schema 内容字节上限（上游别名）。
	MaxSchemaBytes = tooldisclose.MaxSchemaBytes
	// MaxSearchLimit 检索上限钳位天花板（上游别名）。
	MaxSearchLimit = tooldisclose.MaxSearchLimit
	// PlaceholderNotice 未加载描述里追加的取回指令（上游别名）。
	PlaceholderNotice = tooldisclose.PlaceholderNotice
	// StageName 本环在 invoke 链上的名字（上游别名）。
	StageName = tooldisclose.StageName
)

// ErrNotLoaded 工具在目录内、schema 未取回——可恢复（上游别名）。
var ErrNotLoaded = tooldisclose.ErrNotLoaded

// ErrNotInCatalog 工具不在目录内——不可恢复（上游别名）。
var ErrNotInCatalog = tooldisclose.ErrNotInCatalog

// ErrSchemaNotDerivable schema 派不出合法调用形态（上游别名）。
var ErrSchemaNotDerivable = tooldisclose.ErrSchemaNotDerivable

// Degenerate 构造退化 schema（上游单条转发）。
func Degenerate() Schema { return tooldisclose.Degenerate() }

// Guidance 取任意错误的门禁指引（上游单条转发）。
func Guidance(err error) string { return tooldisclose.Guidance(err) }

// MergeLoaded 合并多份已加载集（上游单条转发）。
func MergeLoaded(sets ...[]string) []string { return tooldisclose.MergeLoaded(sets...) }

// NewCatalog 按默认检索上限构造目录（上游单条转发）。
func NewCatalog(tools []Tool) *Catalog { return tooldisclose.NewCatalog(tools) }

// NewCatalogWithLimit 构造目录并指定检索上限（上游单条转发）。
func NewCatalogWithLimit(tools []Tool, limit int) *Catalog {
	return tooldisclose.NewCatalogWithLimit(tools, limit)
}

// NewGate 基于目录构造门禁（上游单条转发）。
func NewGate(c *Catalog) *Gate { return tooldisclose.NewGate(c) }

// Placeholder 构造未加载工具的占位披露面（上游单条转发）。
func Placeholder(name, description string) Exposure {
	return tooldisclose.Placeholder(name, description)
}

// PlaceholderDescription 给描述追加取回指令（上游单条转发）。
func PlaceholderDescription(description string) string {
	return tooldisclose.PlaceholderDescription(description)
}

// Retryable 该错误是否值得重试（上游单条转发）。
func Retryable(err error) bool { return tooldisclose.Retryable(err) }

// SignatureOf 从 schema 派生位置调用形态（上游单条转发；toolname 净化单源在上游）。
func SignatureOf(t Tool) (string, error) { return tooldisclose.SignatureOf(t) }

// Stage 把工具披露门接成 invoke 链上的一环（上游单条转发）。
func Stage(cat *Catalog) invoke.Stage { return tooldisclose.Stage(cat) }
