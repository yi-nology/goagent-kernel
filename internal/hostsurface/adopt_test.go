// adopt_test.go —— 接入指针判据的正负用例（issue #635）。
//
// 门禁纪律：改任何判定逻辑必须同时给「坏实现会红」的用例——只测「好实现
// 能过」的用例，一个把指针存在性检查删掉的错实现照样全过。
package hostsurface

import (
	"strings"
	"testing"
)

func adoptTestFacts() AdoptionFacts {
	return AdoptionFacts{
		SelfRepo: "goagent-kernel",
		TestIndex: map[string]bool{
			"coord/TestStoreAdapterContractSuite": true,
			"ownership/TestAuthorityContract":     true,
		},
		RegisteredPackages: map[string]bool{"sidetest": true, "ownership/ownershiptest": true},
	}
}

func adoptGoodRegistry() *AdoptionRegistry {
	return &AdoptionRegistry{
		Version: 1,
		Suites: []AdoptSuite{
			{Pkg: "sidetest", Entries: []string{"Run", "RunSinkContract"}, Scenarios: "34+6"},
			{Pkg: "ownership/ownershiptest", Entries: []string{"Run"}, Scenarios: "11"},
		},
		Adoptions: []AdoptPointer{
			{Repo: "goagent-kernel", Suite: "sidetest", Entry: "Run", Pkg: "coord", Test: "TestStoreAdapterContractSuite"},
			{Repo: "acme-kernel", Suite: "sidetest", Entry: "Run", Pkg: "store", Test: "TestStoreContract",
				Evidence: "acme PR #12", AsOf: "2026-12-09"},
		},
	}
}

func TestJudgeAdoptionPassesGoodRegistry(t *testing.T) {
	if problems := JudgeAdoption(adoptGoodRegistry(), adoptTestFacts()); len(problems) != 0 {
		t.Fatalf("合法登记不得红: %v", problems)
	}
}

func TestJudgeAdoptionSelfPointerMustExist(t *testing.T) {
	reg := adoptGoodRegistry()
	reg.Adoptions[0].Test = "TestNoSuchTest" // 本仓指针指向不存在的测试
	problems := JudgeAdoption(reg, adoptTestFacts())
	if !hasPrefix(problems, "本仓接入指针指向不存在的测试") {
		t.Fatalf("本仓指针说谎未被打红——判据没有牙齿: %v", problems)
	}
}

func TestJudgeAdoptionDownstreamNeedsEvidence(t *testing.T) {
	reg := adoptGoodRegistry()
	reg.Adoptions[1].Evidence = "" // 跨仓指针不留证据
	problems := JudgeAdoption(reg, adoptTestFacts())
	if !hasPrefix(problems, "跨仓接入指针") || !strings.Contains(strings.Join(problems, "\n"), "evidence") {
		t.Fatalf("跨仓指针缺 evidence 未被打红: %v", problems)
	}

	reg2 := adoptGoodRegistry()
	reg2.Adoptions[1].AsOf = ""
	problems2 := JudgeAdoption(reg2, adoptTestFacts())
	if !strings.Contains(strings.Join(problems2, "\n"), "as-of") {
		t.Fatalf("跨仓指针缺 as-of 未被打红: %v", problems2)
	}
}

func TestJudgeAdoptionUnknownSuiteAndEntry(t *testing.T) {
	reg := adoptGoodRegistry()
	reg.Adoptions = append(reg.Adoptions, AdoptPointer{
		Repo: "goagent-kernel", Suite: "nosuch/suite", Entry: "Run", Pkg: "x", Test: "TestY",
	})
	problems := JudgeAdoption(reg, adoptTestFacts())
	if !hasPrefix(problems, "接入指针") || !strings.Contains(strings.Join(problems, "\n"), "未登记套件") {
		t.Fatalf("未登记套件的指针未被打红: %v", problems)
	}

	reg2 := adoptGoodRegistry()
	reg2.Adoptions[0].Entry = "RunBogus"
	problems2 := JudgeAdoption(reg2, adoptTestFacts())
	if !strings.Contains(strings.Join(problems2, "\n"), "不在套件入口清单") {
		t.Fatalf("入口不在清单内的指针未被打红: %v", problems2)
	}
}

func TestJudgeAdoptionSuiteShape(t *testing.T) {
	reg := adoptGoodRegistry()
	reg.Suites = append(reg.Suites, AdoptSuite{Pkg: "sidetest", Entries: []string{"Run"}})
	if problems := JudgeAdoption(reg, adoptTestFacts()); !hasPrefix(problems, "套件重复登记") {
		t.Fatalf("套件重复登记未被打红: %v", problems)
	}

	reg2 := adoptGoodRegistry()
	reg2.Suites[0].Entries = nil
	if problems := JudgeAdoption(reg2, adoptTestFacts()); !strings.Contains(strings.Join(problems, "\n"), "入口清单为空") {
		t.Fatalf("入口清单为空未被打红: %v", problems)
	}

	// 套件必须在 api-lifecycle 清单内。
	reg3 := adoptGoodRegistry()
	reg3.Suites[0].Pkg = "nosuch/pkg"
	if problems := JudgeAdoption(reg3, adoptTestFacts()); !strings.Contains(strings.Join(problems, "\n"), "不在 api-lifecycle 清单内") {
		t.Fatalf("清单外套件未被打红: %v", problems)
	}
}

func TestBuildTestIndexFindsLocalTests(t *testing.T) {
	// 用本仓自己当夹具：判据本体所在包的测试必须能被索引到。
	index, err := BuildTestIndex("../..")
	if err != nil {
		t.Fatal(err)
	}
	// 键 = 根相对的 包目录/TestName；本文件在 internal/hostsurface 下。
	if !index["internal/hostsurface/TestBuildTestIndexFindsLocalTests"] {
		t.Fatal("索引里找不到本测试——BuildTestIndex 没有扫到本包")
	}
}

func hasPrefix(problems []string, prefix string) bool {
	for _, p := range problems {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func hasPrefixAny(problems []string, prefix string) bool { return hasPrefix(problems, prefix) }
