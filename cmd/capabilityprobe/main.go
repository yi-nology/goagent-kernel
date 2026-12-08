// Command capabilityprobe —— 「能力探测型用例是否真跑」的机械判据（issue #606）。
//
// # 守的是什么
//
// 本仓 AGENTS.md「门禁绿 ≠ 机制成立」一节记录过实录：带 `t.Skip` 的用例在
// `make check` 输出里与真跑通过**完全一样**（都是 `ok`）。`ptc` 的两条内存兜底
// 端到端验收用例靠 `ptc.MemoryLimitSupported()` 探测，探测失败即 `t.Skip`——
// 此前测试注释错误地断言「CI ubuntu-24.04 上真跑」，而 `docs/CROSS-ENV-VERIFY-20261021.md`
// 早已实测证明 GitHub Actions 容器化 runner 建不出带 `memory.max` 的子 cgroup
// （`mkdir /sys/fs/cgroup/...: permission denied`）。
//
// # 判据两档（不让 CI 永久红，也不让特权机静默跳过）
//
// 本探针**独立**判一次「本环境能不能建出带 memory.max 的 cgroup」（候选顺序与
// ptc 的 `cgroupCandidates()` 同款：进程自己的 cgroup 优先、统一层级根兜底），
// 并与被检对象 `ptc.MemoryLimitSupported()` 交叉对账：
//
//  1. **常规档（默认，用于 `make unit` / CI）**：
//     - 探针结论与 `ptc.MemoryLimitSupported()` **必须一致**——两边不一致说明
//     被检对象探测逻辑自身漂移，当场**判红**；
//     - 非 Linux 显式打印平台跳过理由并 exit 0；
//     - 容器化/无委派写权限的 Linux（如 GitHub Actions ubuntu-24.04）如实打印
//     缺失特征并指向 `docs/acceptance-paths.yaml` 的 `ptc-memory-limit` 路径
//     （`make ptc-memlimit-e2e`），exit 0（不造一条常年红的假门禁）。
//  2. **严格档（`--strict`，用于特权 Linux 验收机 `make ptc-memlimit-e2e`）**：
//     - Linux 上 `Supported=false` 一律**判红（exit 1）**——声明要真验内存兜底的
//     环境缺能力时必须当场暴露，绝不静默跳过。
//
// 用法：
//
//	go run ./cmd/capabilityprobe            # 探测能力 + 与 ptc.MemoryLimitSupported() 交叉对账
//	go run ./cmd/capabilityprobe --strict   # 严格档：Linux 缺 memory.max 写权限即红（特权机验收）
//	go run ./cmd/capabilityprobe --json     # 机器可读输出
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path"
	"runtime"
	"strings"

	"github.com/yi-nology/goagent-kernel/ptc"
)

type probeResult struct {
	OS              string   `json:"os"`
	Supported       bool     `json:"supported"`
	PTCSupported    bool     `json:"ptcSupported"`
	Controllers     string   `json:"cgroupControllers"`
	SelfCgroup      string   `json:"selfCgroup"`
	SubCgroupMade   bool     `json:"subCgroupMade"`
	MemoryMaxWrote  bool     `json:"memoryMaxWrote"`
	MemoryMaxRead   string   `json:"memoryMaxRead"`
	SkipReason      string   `json:"skipReason,omitempty"`
	Notes           []string `json:"notes,omitempty"`
	MissingFeatures []string `json:"missingFeatures,omitempty"`
}

func main() {
	asJSON := flag.Bool("json", false, "输出机器可读 JSON")
	strict := flag.Bool("strict", false, "严格档：Linux 缺带 memory.max 的子 cgroup 能力即红（特权验收机用）")
	flag.Parse()

	res := probe()

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	} else {
		for _, n := range res.Notes {
			fmt.Printf("capabilityprobe: %s\n", n)
		}
		if res.SkipReason != "" {
			fmt.Printf("capabilityprobe: 跳过——%s\n", res.SkipReason)
		} else {
			fmt.Printf("capabilityprobe: 内存上限能力=%v（ptc.MemoryLimitSupported=%v，子 cgroup 建出=%v，memory.max 写入=%v，读回=%q）\n",
				res.Supported, res.PTCSupported, res.SubCgroupMade, res.MemoryMaxWrote, res.MemoryMaxRead)
			if !res.Supported && !*strict {
				fmt.Println("capabilityprobe: 当前为容器化/无委派写权限的 Linux 环境（见 docs/CROSS-ENV-VERIFY-20261021.md）；ptc 用例已先验 localFact（fail-closed 拒收 MaxMemory + 宿主存活），真 OOM 验收请于特权机跑 make ptc-memlimit-e2e")
			}
		}
	}

	if err := verdict(res, *strict); err != nil {
		fmt.Fprintf(os.Stderr, "capabilityprobe: %v\n", err)
		os.Exit(1)
	}
}

// verdict 把探测结果翻译成门禁结论（纯函数，退出码的唯一决定者）。
//
// 规则：
//   - 非 Linux 必须带 SkipReason（无理由跳过 ⇒ 红，防静默）；带理由且未谎报支持 ⇒ 绿；
//   - Linux 上 SkipReason 必须为空，且探针 Supported 必须与 ptc.MemoryLimitSupported() 一致
//     （两者漂移说明探测逻辑自身出错 ⇒ 常规/严格两档一律判红）；
//   - strict=true 时，Linux 上 Supported=false ⇒ **判红**（特权验收机缺能力即环境回归）；
//   - strict=false 时，Linux 上 Supported=false 且与 ptc 一致 ⇒ 透明打印后放行（容器化 runner 真实形态）。
func verdict(res probeResult, strict bool) error {
	if res.SkipReason != "" {
		if res.Supported {
			return fmt.Errorf("跳过形态不得同时声称 supported=true（skipReason=%q）", res.SkipReason)
		}
		return nil
	}
	if res.OS != "linux" {
		return fmt.Errorf("非 Linux 平台（%s）未给出跳过理由——禁止静默跳过", res.OS)
	}
	if res.Supported != res.PTCSupported {
		return fmt.Errorf("独立探针（supported=%v）与 ptc.MemoryLimitSupported()（%v）结论不一致——被检对象探测逻辑漂移",
			res.Supported, res.PTCSupported)
	}
	if strict && !res.Supported {
		return fmt.Errorf("严格档（--strict）要求本 Linux 环境可建带 memory.max 的 cgroup，但能力缺失（环境回归）。\n"+
			"  缺失特征：%s", strings.Join(res.MissingFeatures, "；"))
	}
	return nil
}

// fsOps 探针用到的文件系统操作（生产 = realFS；用例 = 假实现）。
//
// # 为什么抽成依赖点
//
// 判据的核心是「Linux 上能力缺失 ⇒ 判红」，而**能力缺失恰恰只发生在
// 非标准环境**（无 memory 控制器 / 建不出子 cgroup / 写不进 memory.max）。
// ⇒ 若文件系统操作写死在本机路径上，这三条分支在 CI 与开发机上都**跑不到**
// ⇒ 用例覆盖不到 ⇒ 判据改坏了也没有信号（2026-12-08 自测时实测过这个形态：
// 判红逻辑写在 main 里时，变异掉它自测仍全绿）。
//
// 故把「读文件 / 建 cgroup / 写文件」抽成 fsOps：生产走真系统调用，用例喂假
// 实现即可把三条失败分支**逐一走一遍**。
type fsOps interface {
	// readTrim 读文件并去空白。
	readTrim(path string) string
	// makeSubCgroup 建子 cgroup，返回其路径。
	makeSubCgroup() (dir string, made bool, err error)
	// writeFile 写文件。
	writeFile(path string, data []byte, perm os.FileMode) error
	// removeAll 清理（探针建出来的临时目录）。
	removeAll(path string) error
}

// realFS 生产实现：直接打系统调用。
type realFS struct{}

func (realFS) readTrim(path string) string { return readTrim(path) }

func (realFS) makeSubCgroup() (string, bool, error) { return makeSubCgroup() }

func (realFS) writeFile(path string, data []byte, perm os.FileMode) error {
	return os.WriteFile(path, data, perm)
}

func (realFS) removeAll(path string) error { return os.RemoveAll(path) }

// probe 独立探测本环境的内存上限能力（生产入口）。
func probe() probeResult {
	res := probeWith(realFS{})
	res.PTCSupported = ptc.MemoryLimitSupported()
	return res
}

// probeWith 用给定的文件系统实现探测能力（生产走 probe，用例走 probeWith）。
func probeWith(fs fsOps) probeResult {
	return probeOn(fs, runtime.GOOS)
}

// probeOn 用给定的文件系统实现与平台名探测能力。
//
// 平台名是**参数**而不是读 runtime.GOOS：判据的三条失败分支（缺控制器 /
// 建不出子 cgroup / 写不进 memory.max）只在 linux 上才有意义，而 CI 与开发
// 机的平台各不相同 ⇒ 若平台判断写死，这三条分支在任何一台机器上都跑不到 ⇒
// 用例只能 t.Skip ⇒ 覆盖门禁看着是绿的，判据改坏了也没信号（这正是 issue
// #606 本身批评的形态：带 t.Skip 的用例与真跑通过长得一样）。
//
// 平台可注入 ⇒ 用例在**任何**平台都能把那三条分支逐一走一遍。
func probeOn(fs fsOps, goos string) probeResult {
	res := probeResult{OS: goos}
	if goos != "linux" {
		res.SkipReason = fmt.Sprintf("仅 linux 有 cgroup v2 的 memory.max 等价物（本平台 %s）", goos)
		return res
	}

	res.Controllers = fs.readTrim("/sys/fs/cgroup/cgroup.controllers")
	res.SelfCgroup = fs.readTrim("/proc/self/cgroup")
	if !strings.Contains(res.Controllers, "memory") {
		res.Notes = append(res.Notes,
			fmt.Sprintf("cgroup.controllers=%q 不含 memory ⇒ 委派的控制器里没有 memory", res.Controllers))
		res.MissingFeatures = append(res.MissingFeatures, "cgroup.controllers 无 memory 控制器")
		return res
	}

	dir, made, err := fs.makeSubCgroup()
	res.SubCgroupMade = made
	if err != nil {
		res.Notes = append(res.Notes, fmt.Sprintf("建子 cgroup 失败: %v", err))
		res.MissingFeatures = append(res.MissingFeatures, fmt.Sprintf("建子 cgroup 失败: %v", err))
		return res
	}
	defer func() { _ = fs.removeAll(dir) }()

	// cgroup v2 的 memory.max 是「写多少上限」；写 1GiB 再读回。
	const want = "1073741824"
	if err := fs.writeFile(dir+"/memory.max", []byte(want), 0o600); err != nil {
		res.Notes = append(res.Notes, fmt.Sprintf("写 memory.max 失败: %v", err))
		res.MissingFeatures = append(res.MissingFeatures, fmt.Sprintf("写 memory.max 失败: %v", err))
		return res
	}
	res.MemoryMaxWrote = true

	got := fs.readTrim(dir + "/memory.max")
	res.MemoryMaxRead = got
	if got != want {
		res.Notes = append(res.Notes, fmt.Sprintf("memory.max 读回=%q 与写入值 %q 不一致", got, want))
		res.MissingFeatures = append(res.MissingFeatures, "memory.max 读回与写入值不一致")
		return res
	}

	res.Supported = true
	return res
}

func readTrim(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// cgroupRoot cgroup v2 统一层级的挂载点。
const cgroupRoot = "/sys/fs/cgroup"

// cgroupCandidates 探针要试的建子组位置，按优先级排。
//
// # 为什么要多个候选（2026-12-08 CI 实测）
//
// 第一次落 CI 时探针只试统一层级根（/sys/fs/cgroup）⇒ 在 GitHub runner 上
// 判红，报「mkdir /sys/fs/cgroup/...: permission denied」。
//
// 但那**不是**环境回归，而是**探针自己定位错了**：真实宿主（非特权）恰恰
// 能在**自己所在的 cgroup 之下**建子组（该层级委派了 memory 控制器），
// 而根层级对非特权用户不可写。⇒ 探针比被检对象（ptc）判得更窄 ⇒ 假红。
//
// ⇒ 候选顺序与 ptc 的 `cgroupCandidates()` 同款：**进程自己的 cgroup 优先，
// 根层级兜底**（根层级需要更高权限）。
func cgroupCandidates(selfCgroup string) []string {
	var out []string
	if own := ownCgroupDir(selfCgroup); own != "" {
		out = append(out, own)
	}
	out = append(out, cgroupRoot)
	return out
}

// ownCgroupDir 从 /proc/self/cgroup 的**统一层级行**（「0::/rel/path」）解析
// 本进程所在 cgroup 的目录。
//
// ⚠️ 必须按 `0::` 前缀**逐行**找：/proc/self/cgroup 可能有多行（v1 与 v2
// 混用时），只有「0::」前缀的那行才是 cgroup v2 的统一层级。
// （第一版探针用「第一个冒号后的段」解析——在多行文件上会取错行。）
func ownCgroupDir(selfCgroup string) string {
	for _, line := range strings.Split(selfCgroup, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "0::") {
			continue
		}
		rel := strings.TrimPrefix(line, "0::")
		if rel == "" || rel == "/" {
			return ""
		}
		return path.Join(cgroupRoot, rel)
	}
	return ""
}

// makeSubCgroup 在候选位置里逐个尝试建子 cgroup，返回第一个成功的路径。
//
// 失败时返回 ("", false, err) —— **失败原因必须带出来**（runner 换底座时，
// 「建不出」与「没有 memory 控制器」是两种不同的失败面）。
func makeSubCgroup() (string, bool, error) {
	self := readTrim("/proc/self/cgroup")
	var tried []string
	for _, base := range cgroupCandidates(self) {
		child := path.Join(base, "capabilityprobe-probe")
		if err := os.Mkdir(child, 0o750); err != nil {
			tried = append(tried, fmt.Sprintf("%s（%v）", base, err))
			continue
		}
		// 建了但没有 memory.max ⇒ 这个层级没启用 memory 控制器，白建。
		if _, err := os.Stat(path.Join(child, "memory.max")); err != nil {
			_ = os.Remove(child)
			tried = append(tried, fmt.Sprintf("%s（无 memory.max）", base))
			continue
		}
		return child, true, nil
	}
	return "", false, fmt.Errorf("候选位置均建不出子 cgroup：%s", strings.Join(tried, "；"))
}
