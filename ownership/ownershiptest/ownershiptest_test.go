// ownershiptest_test.go —— 套件**自测层**（与 ownership/adopt_contract_test.go
// 的「宿主接入层」是两层各判一件事）：套件自身的场景装配有没有坏——
// factory 返回 nil 必须硬失败；判定面（MemoryAuthority）过全场景。
// 判据本体在 sidetest 同族的自测惯例里：套件自己也要能被自己验收。
package ownershiptest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/yi-nology/goagent-kernel/ownership"
)

// memoryFactory 本包自测用的参考权威（与 ownership.NewMemoryAuthority 同源）。
func memoryFactory(t *testing.T) ownership.Authority {
	a, err := ownership.NewMemoryAuthority(ownership.RegionMap{
		"d-1": "region-a",
		"d-2": "region-b",
	})
	if err != nil {
		t.Fatalf("构造 MemoryAuthority 失败: %v", err)
	}
	return a
}

// TestRunMemoryAuthorityPasses 判定面参考实现必须过全场景（套件装配坏了这里第一个红）。
func TestRunMemoryAuthorityPasses(t *testing.T) {
	Run(t, memoryFactory)
}

// TestScenarioCountMatchesDoc 场景数与包注释声明一致（11）——文档数字有主
// （docsync 同款纪律在套件内的落点）：AST 数自家源码里的 t.Run 注册点，
// 改场景必须同批改包注释，否则这里红。
func TestScenarioCountMatchesDoc(t *testing.T) {
	fset := token.NewFileSet()
	af, err := parser.ParseFile(fset, "ownershiptest.go", nil, 0)
	if err != nil {
		t.Fatalf("解析套件源码失败: %v", err)
	}
	count := 0
	ast.Inspect(af, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "t" {
				count++
			}
		}
		return true
	})
	if count != 11 {
		t.Fatalf("t.Run 场景注册数 %d ≠ 包注释声明的 11——改场景必须同批改包注释", count)
	}
}
