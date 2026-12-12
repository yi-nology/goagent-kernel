// Package delta 是增量节流（(kind,iteration) 键控 + 跨分片标签分流）的**兼容门面**
// （核心已于 oagentkit/runtime v0.15.0 上抛至 github.com/oagentkit/runtime/delta，
// 参见 oagentkit/runtime#170/#171 / kernel#660）。
//
// 生命周期: Stable（v0.33.0 定级；已转纯别名/单条转发门面，计划在下一 minor
// 拆除——详见 docs/MATURITY.md「待废弃」）。
//
// Deprecated: 请直接 import github.com/oagentkit/runtime/delta 并使用
// delta.Pacer / delta.Splitter / delta.Pub / delta.New / delta.NewSplitter /
// delta.NewSplitterTags / delta.FlushInterval / delta.FlushBytes / delta.CapBytes /
// delta.ThinkOpenTag / delta.ThinkCloseTag。
// 本包导出符号均为编译期同一类型/常量别名或单条上游转发，零运行时逻辑，
// 受 architecture-policy.yaml 的 harness-facade-stays-facade 门禁约束不得回胖。
//
// 本门面在位期间，本仓对 github.com/oagentkit/runtime 的依赖边**只剩这一条
// 门面转发**（OAGENTKIT-OVERLAP §四 的「唯一依赖边」随下沉闭环——门面拆除后归零）。
package delta

import (
	"github.com/oagentkit/runtime/delta"
)

type (
	// Pacer 按 (kind, iteration) 键控的增量节流集合（上游 delta.Pacer 别名）。
	Pacer = delta.Pacer
	// Pub 一次待发布增量（上游 delta.Pub 别名）。
	Pub = delta.Pub
	// Splitter 跨分片标签分流器（上游 delta.Splitter 别名）。
	Splitter = delta.Splitter
)

const (
	// FlushInterval 节流窗口（上游 delta.FlushInterval 别名）。
	FlushInterval = delta.FlushInterval
	// FlushBytes 缓冲字节下限（上游 delta.FlushBytes 别名）。
	FlushBytes = delta.FlushBytes
	// CapBytes 单轮单类增量发布总量帽（上游 delta.CapBytes 别名）。
	CapBytes = delta.CapBytes
	// ThinkOpenTag 推理段起始标签缺省值（上游 delta.ThinkOpenTag 别名）。
	ThinkOpenTag = delta.ThinkOpenTag
	// ThinkCloseTag 推理段结束标签缺省值（上游 delta.ThinkCloseTag 别名）。
	ThinkCloseTag = delta.ThinkCloseTag
)

// New 构造节流器（上游单条转发）。
func New() *Pacer { return delta.New() }

// NewSplitter 构造分流器，缺省 <think>/</think> 标签对（上游单条转发）。
func NewSplitter() *Splitter { return delta.NewSplitter() }

// NewSplitterTags 构造分流器并指定标签对（上游单条转发）。
func NewSplitterTags(openTag, closeTag string) *Splitter {
	return delta.NewSplitterTags(openTag, closeTag)
}
