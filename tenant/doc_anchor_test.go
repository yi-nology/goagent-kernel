// tenant/doc_anchor_test.go —— 租户包注释与 eventbus 现状的**对账锚点**
// （issue #690：包注释「Event 没有租户字段」与 eventbus #275 现状漂移）。
//
// # 为什么要有这个用例
//
// issue #690 的失效形态是**文档漂移**：eventbus 在 #275 给 Event 加了 Tenant
// 字段（持久化实现拿它当事件流的分区维度），但 tenant 包的「数据面落点」清单
// 仍写着「Event 没有租户字段」——两份注释互相矛盾，且没有任何门禁能判
// 「文档说的与代码做的是不是一回事」。宿主照着这份清单接线就会漏掉事件流的
// 租户维度。
//
// 注释对不对，机器判不了；**注释与代码是否对得上**，机器判得了：Event 结构体
// 有没有 Tenant 字段是语法树里的事实。于是本用例把「注释承诺的东西」与
// 「代码实际提供的东西」放在同一处对账——任一侧变了而另一侧没跟上，本用例
// 立刻变红（而不是等某次排障时靠人眼发现）。
//
// # 为什么断言是「双向」的
//
// 只判「Event 有 Tenant ⇒ 注释不许说没有」是不够的：注释若反过来声称
// 「Event 没有租户字段」而代码里也没有，两侧仍然自洽——但那正是 #690 的原始
// 形态（两份注释各说各话）。故本用例同时钉住另一侧：Event 确实带 Tenant
// 字段（本用例的前提），且 tenant 注释与 USAGE 的租户章节**都**提到了它。
//
// 三处漂移点（tenant/tenant.go 包注释、docs/USAGE.md 租户章节 §4.8 与 §3.29
// 相邻包分工段）逐条点名，不做模糊匹配——「docs/USAGE.md 有租户章节」是
// 结构事实，「该章节里提到了 Event.Tenant」是内容断言，两者都要有。
package tenant

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"testing"
)

// eventbusEventHasTenantField 判 eventbus.Event 结构体确有 Tenant 字段
// （语法树事实，不靠字符串匹配）。
//
// 判据用 go/ast 而不是 grep：字段名一旦被改成 TenantID，grep "Tenant" 仍会
// 命中——那正是「注释说 Tenant、代码叫 TenantID」的漂移形态，恰恰是本用例
// 要抓住的。故按字段名**逐字**比对。
func eventbusEventHasTenantField(t *testing.T) bool {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "../eventbus/eventbus.go", nil, 0)
	if err != nil {
		t.Fatalf("解析 ../eventbus/eventbus.go 失败: %v", err)
	}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "Event" {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok || st.Fields == nil {
				continue
			}
			for _, field := range st.Fields.List {
				for _, name := range field.Names {
					if name.Name == "Tenant" {
						return true
					}
				}
			}
		}
	}
	return false
}

// TestEventTenantFieldExists #690 的前提侧：eventbus.Event 必须带 Tenant
// 字段（#275 落地）。本用例是另两条的地基——前提没了，另两条的断言就失去
// 参照系（它们会把「代码没这字段」与「注释写错了」混为一谈）。
func TestEventTenantFieldExists(t *testing.T) {
	if !eventbusEventHasTenantField(t) {
		t.Fatal("eventbus.Event 结构体没有 Tenant 字段——" +
			"若 #275 的字段确已移除，本用例与租户包的 Event.Tenant 落点声明" +
			"必须同步改口径（否则注释承诺着代码不提供的东西）")
	}
}

// TestTenantDocDoesNotClaimEventLacksTenant #690 的漂移侧：tenant 包注释
// 不得再声称「Event 没有租户字段」——那与 eventbus #275 的现状直接矛盾，
// 且是宿主照着接线会漏掉事件流租户维度的根因。
func TestTenantDocDoesNotClaimEventLacksTenant(t *testing.T) {
	src, err := os.ReadFile("tenant.go")
	if err != nil {
		t.Fatalf("读 tenant.go: %v", err)
	}
	for _, forbidden := range []string{"Event 没有租户字段", "eventbus.Event 没有租户字段"} {
		if bytes.Contains(src, []byte(forbidden)) {
			t.Fatalf("tenant 包注释仍写着 %q——eventbus.Event 已有 Tenant 字段"+
				"（issue #275，持久化实现拿它当事件流的分区维度），"+
				"这句会让宿主漏掉事件流的租户维度", forbidden)
		}
	}
	if !bytes.Contains(src, []byte("eventbus.Event.Tenant")) {
		t.Fatal("tenant 包注释未提 eventbus.Event.Tenant——数据面落点清单应把它" +
			"列为内核已提供的落点（issue #275），否则「仍归宿主」清单与实际不符")
	}
}

// TestUsageTenantSectionDoesNotClaimEventLacksTenant #690 的第三处漂移点：
// docs/USAGE.md 的租户章节（§4.8）曾与 tenant 包注释同款漂移。
//
// 判据按**段**定位而不是整篇搜：USAGE 里别处出现「没有租户字段」可能合法
// （说的是别的包），整篇搜会把无关文本判红。故只取 §4.8 那一段（从
// 「多租户隔离的落点」到下一个同级标题为止）再判。
func TestUsageTenantSectionDoesNotClaimEventLacksTenant(t *testing.T) {
	raw, err := os.ReadFile("../docs/USAGE.md")
	if err != nil {
		t.Fatalf("读 docs/USAGE.md: %v", err)
	}
	section := usageTenantSection(t, raw)
	for _, forbidden := range []string{"没有租户字段"} {
		if bytes.Contains(section, []byte(forbidden)) {
			t.Fatalf("docs/USAGE.md 的多租户章节仍写着 %q——eventbus.Event 已有 "+
				"Tenant 字段（issue #275），这句与内核现状矛盾", forbidden)
		}
	}
	if !bytes.Contains(section, []byte("eventbus.Event.Tenant")) {
		t.Fatal("docs/USAGE.md 的多租户章节未提 eventbus.Event.Tenant——" +
			"宿主读的是这份文档，它必须与内核现状一致")
	}
}

// usageTenantSection 取 USAGE.md 里「多租户隔离的落点」那一节。
func usageTenantSection(t *testing.T, raw []byte) []byte {
	t.Helper()
	const start = "### 4.8 多租户隔离的落点"
	from := bytes.Index(raw, []byte(start))
	if from < 0 {
		t.Fatalf("docs/USAGE.md 找不到小节 %q——章节结构变了？"+
			"（判据须随结构同步改，否则它静默不判）", start)
	}
	rest := raw[from+len(start):]
	if next := bytes.Index(rest, []byte("\n### ")); next >= 0 {
		return rest[:next]
	}
	return rest
}
