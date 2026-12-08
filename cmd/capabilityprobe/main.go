// Command capabilityprobe —— 「能力探测型用例在 CI 上真跑」的机械判据。
//
// # 守的是什么
//
// 本仓 AGENTS.md「门禁绿 ≠ 机制成立」一节记录过一次实录：带 `t.Skip` 的用例
// 在 `make check` 的输出里与真跑通过**完全一样**（都是 `ok`）。当时 ptc 的两条
// 内存兜底端到端验收用例靠 `ptc.MemoryLimitSupported()` 探测，探测失败即
// `t.Skip`——而「这条路径在 CI 上会被执行吗」**只有注释在断言**（issue #606）。
//
// GitHub runner 是容器化的：「cgroup v2 控制器可见」≠「能建出子 cgroup 并写
// memory.max」（2026-12-08 实测：两个候选位置 mkdir 均 permission denied）。
// runner 镜像换底座就可能翻掉 ⇒ 翻掉之后，那两条验收用例（子进程超限被内核杀、
// 父侧收到「执行域异常终止」、宿主存活）**无声消失**，全绿依旧。
//
// # 判据形态（独立探测 + 交叉对账 + 基线对账）
//
//  1. **独立探测**：本探针**不复用** ptc 的判定逻辑，自己判一次「本环境能不能
//     建出带 memory.max 的 cgroup」——读 `/sys/fs/cgroup/cgroup.controllers` →
//     真建子 cgroup → 写 memory.max → 读回 → 清理。
//  2. **交叉对账**：读 `ptc.MemoryLimitSupported()` 的结论与探针结论**比一次**。
//     两侧不一致 ⇒ 判红（被检对象的探测逻辑漂移了 ⇒ 它判错时也会带着用例一起
//     判错 ⇒ 一致地错 ⇒ 反而没有信号）。
//     注：对账是**读结论**，不是**复用逻辑**——判定仍由探针自己的事实做出。
//  3. **基线对账**：与 `docs/capability-baseline.yaml` 比一次——记录「本仓 CI
//     环境实测具备哪些能力」，从而把「能力**从有变无**」变成可判的回归。
//
// # 判定面
//
//   - 能力成立 ⇒ 绿；
//   - 平台不适用（非 Linux）⇒ 显式跳过（打印理由，退出码 0）；
//   - Linux 上能力缺失 ⇒
//     · 基线登记 `memory_max_cgroup: true` ⇒ **判红**（能力回归）；
//     · 基线登记 `false` ⇒ **显式告警但不判红**（已登记的平台限制）；
//     · 基线文件缺失 / 不可读 / 未登记该能力 ⇒ **判红**（判据输入面缺失
//     ⇒ 判据失能；失不能变成绿）。
//   - `--strict`（特权 Linux 验收机用）⇒ 能力缺失一律判红。
//
// # 为什么不是「能力缺失即硬红」
//
// 第一版把「能力缺失」判成硬红 ⇒ 2026-12-08 首次落 CI 即红 ⇒ CI 永久红 ⇒
// 门禁被整体绕过 ⇒ 比「静默跳过」更坏。而托管 runner 建不出带 memory.max 的
// 子 cgroup 是**已知的平台事实**（基线登记的就是它）⇒ 正确处置是「显式可见」
// 而非「永久变红」；真机验收另有通道（`make ptc-memlimit-e2e`：--strict +
// 禁 skip 的 e2e 用例）。
//
// 用法：
//
//	go run ./cmd/capabilityprobe            # 常规档（CI 用）
//	go run ./cmd/capabilityprobe --json     # 机器可读输出（事实 + 判定）
//	go run ./cmd/capabilityprobe --strict   # 严格档（特权验收机用）
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

// verdictReport 判定结论的机器可读形态。
type verdictReport struct {
	Red   bool     `json:"red"`
	Error string   `json:"error,omitempty"`
	Notes []string `json:"notes,omitempty"`
}

// report --json 的输出：事实 + 结论（一个自包含的快照）。
type report struct {
	probeResult
	Verdict verdictReport `json:"verdict"`
}

func main() {
	asJSON := flag.Bool("json", false, "输出机器可读 JSON")
	strict := flag.Bool("strict", false, "严格档：Linux 缺带 memory.max 的子 cgroup 能力即红（特权验收机用）")
	flag.Parse()

	res := probe()
	baselineFile := resolveBaselineFile()
	j := judge(res, baselineFile, *strict)

	if *asJSON {
		out := report{
			probeResult: res,
			Verdict: verdictReport{
				Red:   j.Red != nil,
				Error: errText(j.Red),
				Notes: j.Notes,
			},
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
	} else {
		for _, n := range res.Notes {
			fmt.Printf("capabilityprobe: %s\n", n)
		}
		if res.SkipReason != "" {
			fmt.Printf("capabilityprobe: 跳过——%s\n", res.SkipReason)
		} else {
			fmt.Printf("capabilityprobe: 内存上限能力=%v（ptc.MemoryLimitSupported=%v，子 cgroup 建出=%v，memory.max 写入=%v，读回=%q）\n",
				res.Supported, res.PTCSupported, res.SubCgroupMade, res.MemoryMaxWrote, res.MemoryMaxRead)
		}
		for _, n := range j.Notes {
			fmt.Printf("capabilityprobe: %s\n", n)
		}
		if !res.Supported && res.SkipReason == "" && !*strict {
			// 能力缺失：**醒目但不判红**（已登记的平台限制；「从有变无」由基线判红）。
			// 目的是把「无声消失」变成「显式可见」——CI 日志里必须留下这句话。
			fmt.Printf("capabilityprobe: ⚠️ 本 CI 环境**不具备**内存兜底能力（memory_max_cgroup）\n")
			fmt.Printf("capabilityprobe:    ⇒ ptc 的两条内存兜底 e2e 验收用例在本环境**静默跳过**（机制未验）\n")
			fmt.Printf("capabilityprobe:    缺失特征：%s\n", strings.Join(res.MissingFeatures, "；"))
			fmt.Printf("capabilityprobe:    基线文件：%s（登记 true 而探测不到 ⇒ 判红）\n", baselineDisplay(baselineFile))
			fmt.Printf("capabilityprobe:    真机验收入口：make ptc-memlimit-e2e（--strict + 禁 skip）\n")
		}
	}

	if j.Red != nil {
		fmt.Fprintf(os.Stderr, "capabilityprobe: %v\n", j.Red)
		os.Exit(1)
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func baselineDisplay(path string) string {
	if path == "" {
		return "未找到"
	}
	return path
}
