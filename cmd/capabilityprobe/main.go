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
// memory.max」。runner 镜像换底座就可能翻掉 ⇒ 翻掉之后，那两条验收用例
// （子进程超限被内核杀、父侧收到「执行域异常终止」、宿主存活）**无声消失**，
// 全绿依旧。
//
// # 判据形态（刻意不复用被检对象的判断逻辑）
//
// 被检对象是 `ptc.MemoryLimitSupported()`（它自己怎么判定是它的事）。本探针
// **独立**判一次「本环境能不能建出带 memory.max 的 cgroup」：
//   - 直接读 `/sys/fs/cgroup/cgroup.controllers`（有没有 memory 控制器）；
//   - 直接读 `/proc/self/cgroup`（本进程在哪个 cgroup、什么层级）；
//   - 实际**建**一个子 cgroup、写入 memory.max、读回、删除。
//
// 两侧口径同源（ptc 的 `memLimitSupported()` 也是「建出带 memory.max 的子
// cgroup」），但**代码各写各的**：探针不 import ptc——一 import 就形成对被检
// 对象的机制依赖（已登记在 architecture-policy.yaml 的 ignore_dirs 理由里），
// 被检对象判错时探针会跟着错 ⇒ 一致地错 ⇒ 反而没有信号。
//
// # 判定面：三级 + 基线对账
//
// 这是**环境能力**判据，不是代码正确性判据。分三种情形：
//
//  1. **能力成立** ⇒ 绿（正常路径）；
//  2. **平台不适用**（非 Linux）⇒ 显式跳过（打印理由，退出码 0）；
//  3. **Linux 上能力缺失** ⇒ 结论取决于**基线**（`docs/capability-baseline.yaml`）：
//     - 基线登记 `memory_max_cgroup: true`、现在探测不到 ⇒ **能力回归** ⇒ 判红；
//     - 基线登记 `false`（已登记的平台限制）⇒ **显式告警但不判红**；
//     - 基线文件找不到 / 不可读 / 未登记该能力 ⇒ **判红**（判据输入面缺失
//     ⇒ 判据失能；失不能变成绿）。
//
// # 为什么不是「能力缺失即硬红」
//
// 第一版把「能力缺失」判成硬红 ⇒ 2026-12-08 首次落 CI 即红（实测：托管 runner
// 的两个候选位置 mkdir 均 permission denied）⇒ CI 永久红 ⇒ 门禁被整体绕过 ⇒
// 比「静默跳过」更坏。而托管 runner 建不出带 memory.max 的子 cgroup 是**已知的
// 平台事实**（基线登记的就是它）⇒ 正确处置是「显式可见」而非「永久变红」。
//
// 而「能力**从有变无**」才是真回归——那由基线对账抓住。
//
// 用法：
//
//	go run ./cmd/capabilityprobe            # 判能力（结论 + 判定说明）
//	go run ./cmd/capabilityprobe --json     # 机器可读输出（事实 + 判定）
package main

import (
	"encoding/json"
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
	asJSON := len(os.Args) > 1 && os.Args[1] == "--json"
	res := probe()
	baselineFile := resolveBaselineFile()
	j := judge(res, baselineFile)

	if asJSON {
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
			fmt.Printf("capabilityprobe: 内存上限能力=%v（子 cgroup 建出=%v，memory.max 写入=%v，读回=%q）\n",
				res.Supported, res.SubCgroupMade, res.MemoryMaxWrote, res.MemoryMaxRead)
		}
		for _, n := range j.Notes {
			fmt.Printf("capabilityprobe: %s\n", n)
		}
		if !res.Supported && res.SkipReason == "" {
			// 能力缺失：**醒目但不判红**（已登记的平台限制；「从有变无」由基线判红）。
			// 目的是把「无声消失」变成「显式可见」——CI 日志里必须留下这句话。
			fmt.Printf("capabilityprobe: ⚠️ 本 CI 环境**不具备**内存兜底能力（memory_max_cgroup）\n")
			fmt.Printf("capabilityprobe:    ⇒ ptc 的两条内存兜底 e2e 验收用例在本环境**静默跳过**（机制未验）\n")
			fmt.Printf("capabilityprobe:    缺失特征：%s\n", strings.Join(res.MissingFeatures, "；"))
			fmt.Printf("capabilityprobe:    基线文件：%s（登记 true 而探测不到 ⇒ 判红）\n", baselineDisplay(baselineFile))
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
