package tooldisclose_test

// 门面自测：别名与上游类型**编译期同一**、单条转发指向上游同物、
// 「两类失败二分」这条核心判据经门面判定与上游逐字一致。
// 判定语义的完整用例在上游（toolgate/tooldisclose 的 16 个测试文件整体随迁）。

import (
	"testing"

	upstream "github.com/oagentkit/toolgate/tooldisclose"
	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/tooldisclose" //nolint:staticcheck // SA1019: 本文件是 Deprecated 兼容门面的自测
)

func TestFacadeTypesAndConstsAreUpstreamIdentical(t *testing.T) {
	var cat *upstream.Catalog
	var gate *upstream.Gate
	var exp upstream.Exposure
	var tl upstream.Tool
	cat = tooldisclose.NewCatalog([]tooldisclose.Tool{{Name: "get_logs"}})
	gate = tooldisclose.NewGate(cat)
	exp = tooldisclose.Placeholder("get_logs", "查日志")
	tl = upstream.Tool{Name: "get_logs"}
	_, _, _, _ = cat, gate, exp, tl

	if tooldisclose.DefaultSearchLimit != upstream.DefaultSearchLimit ||
		tooldisclose.MaxSearchLimit != upstream.MaxSearchLimit ||
		tooldisclose.MaxDescriptionLen != upstream.MaxDescriptionLen ||
		tooldisclose.MaxParamDescriptionLen != upstream.MaxParamDescriptionLen ||
		tooldisclose.MaxSchemaBytes != upstream.MaxSchemaBytes ||
		tooldisclose.PlaceholderNotice != upstream.PlaceholderNotice ||
		tooldisclose.StageName != upstream.StageName ||
		tooldisclose.DegenerateType != upstream.DegenerateType {
		t.Fatal("常量别名与上游不一致")
	}
}

func TestFacadeFailureDichotomyHitsUpstream(t *testing.T) {
	// 两类失败二分（本包存在的理由）经门面判定与上游一致：
	// 在目录未取回 = 可恢复重试；不在目录 = 不可恢复直拒。
	cat := tooldisclose.NewCatalog([]tooldisclose.Tool{
		{Name: "get_logs", Description: "查日志", Schema: tooldisclose.Degenerate()},
	})
	gate := tooldisclose.NewGate(cat)

	errLoaded := gate.Check("get_logs") // 在目录、未取回
	if !errors.Is(errLoaded, tooldisclose.ErrNotLoaded) || !tooldisclose.Retryable(errLoaded) {
		t.Fatalf("未取回必须是 ErrNotLoaded 且可重试（实得 %v）", errLoaded)
	}
	errAbsent := gate.Check("ghost") // 不在目录
	if !errors.Is(errAbsent, tooldisclose.ErrNotInCatalog) || tooldisclose.Retryable(errAbsent) {
		t.Fatalf("不在目录必须是 ErrNotInCatalog 且不可重试（实得 %v）", errAbsent)
	}
	if tooldisclose.Guidance(errLoaded) == "" {
		t.Fatal("门禁错误必须带指引")
	}
}

func TestFacadeSignatureForwarding(t *testing.T) {
	tl := tooldisclose.Tool{
		Name: "get-logs",
		Schema: tooldisclose.Schema{
			Type:       "object",
			Properties: map[string]tooldisclose.Param{"host": {}, "count": {}, "since": {}},
			Required:   []string{"host"},
		},
	}
	sig, err := tooldisclose.SignatureOf(tl)
	if err != nil {
		t.Fatal(err)
	}
	up, upErr := upstream.SignatureOf(tl)
	if sig != up || (upErr == nil) != (err == nil) {
		t.Fatalf("转发与上游不一致：%q vs %q", sig, up)
	}
}

// TestFacadeEveryForwarderReached 门面包的覆盖率语义：每条转发语句就是一句
// 「目标与参数序对不对」的判定——编译得过、语义却错是转发壳唯一的错法，
// 故每个转发口都必须被真实调到并对照上游同物。
func TestFacadeEveryForwarderReached(t *testing.T) {
	if got, up := tooldisclose.MergeLoaded([]string{"b", "a"}, []string{"a", "c"}),
		upstream.MergeLoaded([]string{"b", "a"}, []string{"a", "c"}); len(got) != len(up) || got[0] != up[0] {
		t.Fatalf("MergeLoaded 转发漂移：%v vs %v", got, up)
	}
	if got, up := tooldisclose.Degenerate(), upstream.Degenerate(); got.Type != up.Type {
		t.Fatal("Degenerate 转发漂移")
	}
	desc := tooldisclose.PlaceholderDescription("查日志")
	if up := upstream.PlaceholderDescription("查日志"); desc != up {
		t.Fatalf("PlaceholderDescription 转发漂移：%q vs %q", desc, up)
	}
	catL := tooldisclose.NewCatalogWithLimit([]tooldisclose.Tool{{Name: "a"}, {Name: "b"}}, 99)
	catU := upstream.NewCatalogWithLimit([]tooldisclose.Tool{{Name: "a"}, {Name: "b"}}, 99)
	if catL.Len() != catU.Len() {
		t.Fatal("NewCatalogWithLimit 转发漂移")
	}

	// Catalog 方法面（经别名直用上游方法）：检索 / 披露 / 加载集。
	cat := tooldisclose.NewCatalog([]tooldisclose.Tool{
		{Name: "get_logs", Description: "查日志", Schema: tooldisclose.Schema{Type: "object"}},
		{Name: "read_file", Description: "读文件", Schema: tooldisclose.Schema{Type: "object"}},
	})
	if got := cat.Search("logs"); len(got) == 0 {
		t.Fatal("Search 转发异常：命中为空")
	}
	_ = catU
	meta := cat.SearchWithMeta("logs")
	_ = meta.Total
	if _, ok := cat.Lookup("get_logs"); !ok {
		t.Fatal("Lookup 异常")
	}
	if !cat.Has("get_logs") || cat.Has("ghost") {
		t.Fatal("Has 异常")
	}
	if _, ok := cat.Load("get_logs"); !ok {
		t.Fatal("Load 异常")
	}
	if !cat.IsLoaded("get_logs") {
		t.Fatal("IsLoaded 异常")
	}
	if len(cat.Loaded()) != 1 || len(cat.Names()) != 2 {
		t.Fatalf("Loaded/Names 异常：%v %v", cat.Loaded(), cat.Names())
	}
	exp, ok := cat.Expose("get_logs")
	if !ok || exp.Schema.Type == "" {
		t.Fatal("Expose 已加载应给完整 schema")
	}
	if all := cat.ExposeAll(); len(all) != 2 {
		t.Fatal("ExposeAll 异常")
	}
	if g := tooldisclose.NewGate(cat); g == nil {
		t.Fatal("NewGate 异常")
	}
}
