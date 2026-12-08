// adopt.go —— 契约套件「下游接入指针」的登记面与判定（issue #635）。
//
// 「宿主接了套件」此前无可机判：接到什么程度算接（全部场景）、下游 CI 怎么
// 声明这一层、接一半（只跑 Run 不跑 RunSink）时本仓无信号——六套件的接入
// 判据散落在 USAGE 各包节的示例里，MATURITY 的「有宿主」格没有统一落点。
//
// 登记面：`docs/contract-adoption.yaml`（suites：七套件的入口清单与场景数；
// adoptions：接入指针 = 仓名 + 套件 + 测试名）。判定三条：
//
//  1. **套件登记必须自洽**：pkg 非空且在 api-lifecycle 清单内、入口清单非空、
//     不重复登记；
//  2. **本仓指针必须真实存在**（repo = 本仓名）：`pkg.TestName` 在仓内测试
//     索引里找得到——对齐 invariantcheck 的「指针必须真实存在」判据，登记面
//     说谎当天即红；
//  3. **跨仓指针必须留证据**：本仓门禁判不了下游仓的测试存在性（如实登记的
//     边界，与 ledgercheck 的两级数据源同纪律）——所以 evidence（PR/commit/
//     复勘说明）与 as-of 必填，缺失即红；**不硬判存在性**，硬判就是误报。
//
// 判据本体在 internal（宿主可复用）；cmd/hostsurfacecheck 只做装配。

package hostsurface

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// AdoptSuite 契约套件的接入判据登记（与套件包注释的「接入契约」段一致——
// 两处不一致 = 登记面自己打架，judgment 只核对形状，语义一致靠 review）。
type AdoptSuite struct {
	// Pkg 套件包路径（如 sidetest、delegate/delegatetest）。
	Pkg string `yaml:"pkg"`
	// Entries 入口函数清单（必须全接才算接入；如 [Run, RunSink]）。
	Entries []string `yaml:"entries"`
	// Scenarios 场景数（人读字段；机判只要求非空）。
	Scenarios string `yaml:"scenarios"`
	// Mutation 变异/负对照面说明（人读字段）。
	Mutation string `yaml:"mutation"`
}

// AdoptPointer 一条接入指针。
type AdoptPointer struct {
	// Repo 接入方仓 short 名（goagent-kernel = 本仓 → 指针机判存在）。
	Repo string `yaml:"repo"`
	// Suite 套件包路径（必须在 suites 清单内）。
	Suite string `yaml:"suite"`
	// Entry 接的入口（人读；须在该套件的 Entries 清单内）。
	Entry string `yaml:"entry"`
	// Pkg 测试所在包目录（本仓指针必填，用于拼 dir/TestName）。
	Pkg string `yaml:"pkg"`
	// Test 测试函数名（Test 前缀）。
	Test string `yaml:"test"`
	// Evidence 证据（本仓指针可空——存在性由门禁直判；跨仓指针必填：
	// PR / commit / 复勘说明）。
	Evidence string `yaml:"evidence"`
	// AsOf 复勘时刻（跨仓指针必填；本仓指针可空——门禁直判不需要日期）。
	AsOf string `yaml:"as-of"`
}

// AdoptionRegistry contract-adoption.yaml 的反序列化形态。
type AdoptionRegistry struct {
	Version   int            `yaml:"version"`
	Suites    []AdoptSuite   `yaml:"suites"`
	Adoptions []AdoptPointer `yaml:"adoptions"`
}

// AdoptionFacts 判定注入的仓库事实。
type AdoptionFacts struct {
	// SelfRepo 本仓 short 名（指针 repo 与它相等 ⇒ 机判存在性）。
	SelfRepo string
	// TestIndex 仓内测试索引（键 = "包目录/TestName"，BuildTestIndex 产出）。
	TestIndex map[string]bool
	// RegisteredPackages api-lifecycle 登记的包集合。
	RegisteredPackages map[string]bool
}

// ParseAdoption 解析 contract-adoption.yaml。
func ParseAdoption(text string) (*AdoptionRegistry, error) {
	var reg AdoptionRegistry
	if err := yaml.Unmarshal([]byte(text), &reg); err != nil {
		return nil, fmt.Errorf("yaml 解析失败: %w", err)
	}
	return &reg, nil
}

// LoadAdoption 读登记面文件（读真文件是门禁纪律本身要求的）。
func LoadAdoption(path string) (*AdoptionRegistry, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读不到接入指针登记面 %s: %w", path, err)
	}
	reg, err := ParseAdoption(string(b))
	if err != nil {
		return nil, fmt.Errorf("接入指针登记面 %s 解析不了: %w", path, err)
	}
	return reg, nil
}

// testFuncRe 测试函数声明（Test 前缀；Example/Fuzz/Benchmark 不算接入证据）。
var testFuncRe = regexp.MustCompile(`^func\s+(Test[A-Za-z0-9_]+)\(`)

// BuildTestIndex 走仓内 *_test.go 建测试索引（键 = "包目录/TestName"，**根
// 相对**：无论 root 传 "." 还是别的形态，键都不带根前缀——登记面写的是
// 包目录，键归一让它与 root 写法解耦）。与 invariantcheck 的索引同构。
func BuildTestIndex(root string) (map[string]bool, error) {
	index := map[string]bool{}
	rootSlash := filepath.ToSlash(root)
	walkErr := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || (strings.HasPrefix(name, ".") && path == root+"/"+name) {
				return filepath.SkipDir
			}
			if strings.HasPrefix(name, ".") && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		dir := filepath.ToSlash(filepath.Dir(path))
		if dir == "." {
			dir = ""
		}
		// 剥掉根前缀：walk 的 path 带 root 原样（相对形态会带 "../.."）。
		if rootSlash != "." && rootSlash != "" && strings.HasPrefix(dir, rootSlash+"/") {
			dir = strings.TrimPrefix(dir, rootSlash+"/")
		}
		for _, line := range strings.Split(string(b), "\n") {
			if m := testFuncRe.FindStringSubmatch(line); m != nil {
				index[dir+"/"+m[1]] = true
			}
		}
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("扫测试索引失败: %w", walkErr)
	}
	return index, nil
}

// JudgeAdoption 接入指针判据（问题清单；空 = 通过）。
func JudgeAdoption(reg *AdoptionRegistry, f AdoptionFacts) []string {
	if reg == nil {
		return []string{"接入指针登记面为 nil——判定失去前提"}
	}
	var problems []string
	suites := map[string]AdoptSuite{}
	for _, s := range reg.Suites {
		switch {
		case strings.TrimSpace(s.Pkg) == "":
			problems = append(problems, "suites 存在无 pkg 的条目")
		case suites[s.Pkg].Pkg != "":
			problems = append(problems, "套件重复登记: "+s.Pkg)
		case !f.RegisteredPackages[s.Pkg]:
			problems = append(problems, fmt.Sprintf("套件 %s 不在 api-lifecycle 清单内——登记面与生命周期清单脱钩", s.Pkg))
		case len(s.Entries) == 0:
			problems = append(problems, fmt.Sprintf("套件 %s 的入口清单为空——「接到什么程度算接」没有答案", s.Pkg))
		}
		suites[s.Pkg] = s
	}

	seen := map[string]bool{}
	for _, a := range reg.Adoptions {
		key := a.Repo + "|" + a.Suite + "|" + a.Test
		if seen[key] {
			problems = append(problems, fmt.Sprintf("接入指针重复: %s", key))
			continue
		}
		seen[key] = true
		if strings.TrimSpace(a.Repo) == "" {
			problems = append(problems, "存在无 repo 的接入指针")
			continue
		}
		s, known := suites[a.Suite]
		if !known {
			problems = append(problems, fmt.Sprintf("接入指针 %s 引用未登记套件 %s——先登记套件再登记接入", a.Repo, a.Suite))
			continue
		}
		if a.Entry != "" && !contains(s.Entries, a.Entry) {
			problems = append(problems, fmt.Sprintf("接入指针 %s/%s 的入口 %s 不在套件入口清单 %v 内",
				a.Repo, a.Suite, a.Entry, s.Entries))
		}
		if a.Repo == f.SelfRepo {
			// 本仓指针：存在性直判——登记面说谎当天即红。
			ref := a.Pkg + "/" + a.Test
			if a.Pkg == "" {
				ref = a.Test
			}
			if !f.TestIndex[ref] {
				problems = append(problems, fmt.Sprintf(
					"本仓接入指针指向不存在的测试: %s（登记面必须指向真实用例）", ref))
			}
			continue
		}
		// 跨仓指针：存在性判不了（如实边界），证据必须留。
		if strings.TrimSpace(a.Evidence) == "" {
			problems = append(problems, fmt.Sprintf(
				"跨仓接入指针 %s/%s 缺 evidence——本仓判不了下游测试存在性，PR/commit/复勘说明必须留痕", a.Repo, a.Suite))
		}
		if strings.TrimSpace(a.AsOf) == "" {
			problems = append(problems, fmt.Sprintf(
				"跨仓接入指针 %s/%s 缺 as-of——跨仓结论会过期，复勘时刻必须登记", a.Repo, a.Suite))
		}
	}
	sort.Strings(problems)
	return problems
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}
