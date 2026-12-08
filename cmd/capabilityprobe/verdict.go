// 判定面：把「探测事实」翻译成「门禁结论」。
//
// # 为什么抽成纯函数
//
// 判据的核心有几条：「能力从有变无 ⇒ 判红」「基线输入面缺失 ⇒ 判红」「探针与
// ptc 结论漂移 ⇒ 判红」。这些**只在非标准环境或异常输入下才触发** ⇒ 若判定
// 写在 main 里，本机（macOS）永远走「跳过」分支 ⇒ 变异掉判红逻辑后自测**依然
// 全绿**（2026-12-08 自测时实测过这个形态：判红逻辑写在 main 里时，变异掉它
// 自测仍全绿）⇒ 判据没有牙齿。
//
// 故把判定抽成纯函数，并让**基线文件路径成为参数**：用例可以喂临时基线文件，
// 把「登记 true」「登记 false」「文件缺失」「文件不可读」「未登记该能力」
// 五种输入面逐一走一遍。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// judgment 一次判定的结论。
//
// Red 非 nil ⇒ 判红（退出码 1）；Notes 是**必须让人看到**的说明（不判红也
// 要打印——「显式可见」正是本判据的目的）。
type judgment struct {
	Red   error
	Notes []string
}

// judge 把「探测事实」翻译成「门禁结论」。
//
// # 红线的判定面
//
//  1. **跳过形态自相矛盾**：跳过却声称 supported=true ⇒ 红。
//  2. **静默跳过**：非 Linux 平台却没给跳过理由 ⇒ 红。
//  3. **探测漂移**：独立探针 ↔ ptc.MemoryLimitSupported() 结论不一致 ⇒ 红。
//  4. **能力回归**：基线登记具备、现在探测不到 ⇒ 红（环境底座变了 / 委派丢了）。
//  5. **输入面缺失**：基线文件找不到或不可读 ⇒ 红（判据失能 ⇒ 不能变成绿）。
//  6. **登记面缺失**：基线文件在、但没登记 memory_max_cgroup ⇒ 红
//     （「能力从有变无」永远判不出来 ⇒ 判据失能）。
//  7. **严格档**：--strict 时能力缺失一律红（特权验收机用）。
//
// 而「基线登记 false + 现在探测不到」⇒ **绿 + 显式告警**：已登记的平台限制。
func judge(res probeResult, baselineFile string, strict bool) judgment {
	// 1) 跳过形态：必须带理由，且不得同时声称支持。
	if res.SkipReason != "" {
		if res.Supported {
			return judgment{
				Red: fmt.Errorf("跳过形态不得同时声称 supported=true（skipReason=%q）", res.SkipReason),
			}
		}
		return judgment{Notes: []string{"显式跳过：" + res.SkipReason}}
	}
	// 2) 非 Linux 却没有跳过理由 ⇒ 静默跳过 ⇒ 红。
	if res.OS != "linux" {
		return judgment{
			Red: fmt.Errorf("非 Linux 平台（%s）未给出跳过理由——禁止静默跳过", res.OS),
		}
	}
	// 3) 交叉对账：独立探针 ↔ ptc.MemoryLimitSupported()。
	if res.Supported != res.PTCSupported {
		return judgment{
			Red: fmt.Errorf("独立探针（supported=%v）与 ptc.MemoryLimitSupported()（%v）结论不一致——被检对象探测逻辑漂移",
				res.Supported, res.PTCSupported),
		}
	}
	// 4) 能力成立 ⇒ 绿（基线若还写 false ⇒ 提示可更新；能力新增不是回归）。
	if res.Supported {
		notes := []string{}
		if v, ok, err := baselineLookup(baselineFile, "memory_max_cgroup"); err == nil && ok && !v {
			notes = append(notes,
				"探测到 memory_max_cgroup 能力，但基线登记为 false ⇒ 可把基线更新为 true（能力新增不是回归，不判红）")
		}
		return judgment{Notes: notes}
	}

	// 5) 能力缺失（Linux）——下面几条都只在这一支触发。
	if strict {
		return judgment{
			Red: fmt.Errorf("严格档（--strict）要求本 Linux 环境可建带 memory.max 的 cgroup，但能力缺失（环境回归）。\n"+
				"  缺失特征：%s", strings.Join(res.MissingFeatures, "；")),
		}
	}
	if baselineFile == "" {
		return judgment{
			Red: fmt.Errorf("能力基线找不到（%s）⇒ 无法判断「能力从有变无」⇒ 判红：判据输入面缺失不能变成绿", baselinePath),
			Notes: []string{
				"基线文件缺失 ⇒ 本判据已失能 ⇒ 判红",
			},
		}
	}
	baseline, err := readBaseline(baselineFile)
	if err != nil {
		return judgment{
			Red: fmt.Errorf("能力基线不可读（%s）：%v ⇒ 无法判断「能力从有变无」⇒ 判红：判据输入面缺失不能变成绿",
				baselineFile, err),
		}
	}
	v, ok := baseline["memory_max_cgroup"]
	if !ok {
		return judgment{
			Red: fmt.Errorf("能力基线未登记 memory_max_cgroup（%s）⇒ 「能力从有变无」永远判不出来 ⇒ 判红：登记面缺失不能变成绿",
				baselineFile),
		}
	}
	if v {
		return judgment{
			Red: fmt.Errorf("能力回归：基线记录本 CI 环境具备 memory_max_cgroup，现在探测不到 ⇒ 环境回归（runner 底座变了 / 委派丢失）。\n"+
				"  机制：ptc 内存兜底的两条 e2e 验收用例依赖此能力；能力没了 ⇒ 用例静默跳过 ⇒ 门禁全绿但机制未验。\n"+
				"  缺失特征：%s", strings.Join(res.MissingFeatures, "；")),
		}
	}
	return judgment{Notes: []string{
		"能力缺失属**已登记的平台限制**（基线登记 false）⇒ 显式告警，不判红",
	}}
}

// baselineLookup 查基线里某项能力的登记值。返回 (值, 是否登记, 读错误)。
func baselineLookup(path, capability string) (bool, bool, error) {
	if path == "" {
		return false, false, fmt.Errorf("基线文件未定位")
	}
	baseline, err := readBaseline(path)
	if err != nil {
		return false, false, err
	}
	v, ok := baseline[capability]
	return v, ok, nil
}

// readBaseline 读基线文件，返回「能力名 → 是否具备」。
//
// 格式：`<能力名>: <true|false>` 逐行；`#` 开头是注释；空行忽略。
func readBaseline(path string) (map[string]bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		out[strings.TrimSpace(name)] = strings.EqualFold(strings.TrimSpace(value), "true")
	}
	return out, nil
}

// baselinePath 能力基线文件（记录「本仓 CI 环境实测具备哪些能力」）。
const baselinePath = "docs/capability-baseline.yaml"

// resolveBaselineFile 定位基线文件：从当前目录逐级向上找。
//
// 为什么不用相对路径直接读：`go run ./cmd/capabilityprobe` 在仓库根跑时相对
// 路径成立，但 `cd cmd/capabilityprobe && go run .` 就读不到 ⇒ 基线「找不到」
// ⇒ 回归判定静默失效 ⇒ 判据悄悄变成恒绿。⇒ 逐级向上找，找不到就明确判红。
func resolveBaselineFile() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for i := 0; i < 8; i++ {
		candidate := filepath.Join(dir, baselinePath)
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}
