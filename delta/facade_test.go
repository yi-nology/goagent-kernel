package delta_test

// 门面自测：别名与上游类型**编译期同一**、单条转发指向上游同物。
// 判定语义的用例在上游（runtime/delta 的 delta_test.go / split_test.go 整体随迁），
// 本文件只钉「门面没有自己的逻辑」。

import (
	"testing"
	"time"

	upstream "github.com/oagentkit/runtime/delta"

	"github.com/yi-nology/goagent-kernel/delta" //nolint:staticcheck // SA1019: 本文件是 Deprecated 兼容门面的自测
)

func TestFacadeTypesAreUpstreamIdentical(t *testing.T) {
	// 类型别名 = 编译期同一类型：上游类型变量接 kernel 侧构造——
	// 别名一旦失配，这几条赋值在编译期就过不去。
	var p *upstream.Pacer
	var sp *upstream.Splitter
	var pub upstream.Pub
	p = delta.New()
	sp = delta.NewSplitter()
	_ = delta.NewSplitterTags("<th>", "</th>")
	pub = upstream.Pub{Kind: "text", Iteration: 1, Seq: 1, Text: "x"}
	_, _, _ = p, sp, pub
}

func TestFacadeConstantsAreUpstreamIdentical(t *testing.T) {
	if delta.FlushInterval != upstream.FlushInterval ||
		delta.FlushBytes != upstream.FlushBytes ||
		delta.CapBytes != upstream.CapBytes {
		t.Fatal("常量别名与上游不一致")
	}
	if delta.ThinkOpenTag != upstream.ThinkOpenTag || delta.ThinkCloseTag != upstream.ThinkCloseTag {
		t.Fatal("标签常量别名与上游不一致")
	}
	if delta.FlushInterval != 400*time.Millisecond {
		t.Fatalf("窗口缺省值漂移：%v", delta.FlushInterval)
	}
}

func TestFacadeForwardersHitUpstream(t *testing.T) {
	// 单条转发：行为与上游直连一致（同一类型上的同一方法）。
	p := delta.New()
	if _, ok := p.Offer("reasoning", 1, "思"); ok {
		t.Fatal("窗口内不应发布")
	}
	sp := delta.NewSplitter()
	r, c := sp.Feed("<think>abc</th")
	// 开标签完整即被消费；尾随 "</th" 可能长成闭标签 → 扣住不发。
	if c != "" || r != "abc" || sp.Pending() != 4 || !sp.InReasoning() {
		t.Fatalf("跨分片扣住语义漂移：r=%q c=%q pending=%d inReason=%v", r, c, sp.Pending(), sp.InReasoning())
	}
}
