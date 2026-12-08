// 探测面：独立判一次「本环境能不能建出带 memory.max 的 cgroup」。
//
// 本文件只放**事实**（看到了什么、建没建出、写没写进去），不放结论——结论由
// verdict.go 从事实 + 基线推出。混在一起就会出现「结论是探测出来的还是猜出来
// 的」分不清。
package main

import (
	"fmt"
	"os"
	"path"
	"runtime"
	"strings"

	"github.com/yi-nology/goagent-kernel/ptc"
)

// probeResult 探针采到的事实。
//
// 只放**事实**（看到了什么、建没建出、写没写进去），不放结论——结论由 judge
// 从事实 + 基线推出。混在一起就会出现「结论是探测出来的还是猜出来的」分不清。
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

// fsOps 探针用到的文件系统操作（生产 = realFS；用例 = 假实现）。
//
// # 为什么抽成依赖点
//
// 判据要能走遍「能力缺失」的三条分支（无 memory 控制器 / 建不出子 cgroup /
// 写不进 memory.max），而**能力缺失恰恰只发生在非标准环境** ⇒ 若文件系统操作
// 写死在本机路径上，这三条分支在 CI 与开发机上都**跑不到** ⇒ 用例覆盖不到 ⇒
// 判据改坏了也没有信号（2026-12-08 自测时实测过这个形态：判红逻辑写在 main 里
// 时，变异掉它自测仍全绿）。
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
//
// 顺带读一次 `ptc.MemoryLimitSupported()` 的结论供**交叉对账**用——读的是结论，
// 不是复用它的判定逻辑（判定仍由探针自己的事实做出）。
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
//
// 路径拼接用 `path.Join`（**POSIX 语义**）而不是 `filepath.Join`：cgroup 路径
// 本来就是 POSIX 形态，与宿主平台无关 ⇒ 用 filepath.Join 会让同一份判据在
// Windows 上算出反斜杠形态的期望值，windows job 直接红（2026-12-08 实测）。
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
