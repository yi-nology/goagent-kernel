// capabilityprobe 的判据自测（issue #606）。
//
// # 为什么探针自己也要有测试
//
// 探针是**判据**（判 CI 环境有没有内存兜底能力）。判据自己有两条失效路径：
//
//  1. **恒绿**：无论环境如何都返回 supported=true ⇒ 能力缺失时也不报 ⇒
//     「无声消失」的病灶原封不动地被搬到新位置；
//  2. **恒红**：无论环境如何都返回 false ⇒ CI 立刻全红 ⇒ 门禁被绕过。
//
// ⇒ 自测必须能证明「判据对**输入**敏感」，而不是「判据跑完了」。
//
// # 曾经的失效形态（2026-12-08 自测时实测）
//
// 判红逻辑原先写在 `main` 里 ⇒ 本机（macOS）永远走「跳过」分支 ⇒ 变异掉
// 「不支持 ⇒ 判红」那条规则后，自测**依然全绿**（假绿）。修法：把判定
// 抽成纯函数 `verdict()`，让「红的那一侧」在本机也可被验。
//
// 同理，探测逻辑原先写死系统调用 ⇒ 「能力缺失」那三条分支在任何机器上
// 都跑不到 ⇒ 用例覆盖不到 ⇒ 覆盖门禁（逐包 70% 下限）直接判红。修法：
// 把文件系统操作抽成 `fsOps` 依赖点，用假实现把三条失败分支逐一走一遍。
package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeFS 可编程的假文件系统：让「能力缺失」的三条分支在任何机器上都能被走到。
type fakeFS struct {
	controllers string   // /sys/fs/cgroup/cgroup.controllers 的内容
	selfCgroup  string   // /proc/self/cgroup 的内容
	makeErr     error    // makeSubCgroup 的错误
	writeErr    error    // writeFile 的错误
	readBack    string   // memory.max 读回值（默认与写入值一致）
	reads       []string // 读过的路径
	writes      []string // 写过的路径
	removed     []string // 清理过的路径
}

func (f *fakeFS) readTrim(path string) string {
	f.reads = append(f.reads, path)
	switch {
	case strings.HasSuffix(path, "/cgroup.controllers"):
		return f.controllers
	case strings.HasSuffix(path, "/self/cgroup"):
		return f.selfCgroup
	case strings.HasSuffix(path, "/memory.max"):
		if f.readBack != "" {
			return f.readBack
		}
		return "1073741824"
	}
	return ""
}

func (f *fakeFS) makeSubCgroup() (string, bool, error) {
	if f.makeErr != nil {
		return "", false, f.makeErr
	}
	return "/sys/fs/cgroup/probe", true, nil
}

func (f *fakeFS) writeFile(path string, _ []byte, _ os.FileMode) error {
	f.writes = append(f.writes, path)
	return f.writeErr
}

func (f *fakeFS) removeAll(path string) error {
	f.removed = append(f.removed, path)
	return nil
}

// TestVerdictRedOnLinuxCapabilityLoss 判据的核心：**Linux 上能力缺失必须判红**。
//
// 这是本判据存在的全部理由（issue #606）：能力没了 ⇒ ptc 的两条内存兜底
// e2e 验收用例静默跳过 ⇒ 门禁全绿但机制未验 ⇒ 无声消失。
func TestVerdictRedOnLinuxCapabilityLoss(t *testing.T) {
	res := probeResult{
		OS:              "linux",
		Supported:       false,
		Controllers:     "cpu io pids",
		MissingFeatures: []string{"cgroup.controllers 无 memory 控制器"},
		Notes:           []string{"委派的控制器里没有 memory"},
	}
	err := verdict(res)
	if err == nil {
		t.Fatal("Linux 上内存兜底能力缺失必须判红（这是本判据存在的全部理由）")
	}
	if !strings.Contains(err.Error(), "环境回归") {
		t.Errorf("判红文案必须点明这是环境回归而非平台不适用，实得 %q", err.Error())
	}
	if !strings.Contains(err.Error(), "cgroup.controllers 无 memory 控制器") {
		t.Errorf("判红文案必须点名缺失特征，实得 %q", err.Error())
	}
}

// TestVerdictGreenOnSupported 支持时判绿（判据不能恒红）。
func TestVerdictGreenOnSupported(t *testing.T) {
	res := probeResult{
		OS:             "linux",
		Supported:      true,
		SubCgroupMade:  true,
		MemoryMaxWrote: true,
		MemoryMaxRead:  "1073741824",
	}
	if err := verdict(res); err != nil {
		t.Fatalf("能力成立时应判绿，实得 %v", err)
	}
}

// TestVerdictSkipOnNonLinux 非 Linux 显式跳过（不判红）——
// Windows job 不该因为没有 cgroup 而红。
func TestVerdictSkipOnNonLinux(t *testing.T) {
	res := probeResult{
		OS:         "windows",
		Supported:  false,
		SkipReason: "仅 linux 有 cgroup v2 的 memory.max 等价物（本平台 windows）",
	}
	if err := verdict(res); err != nil {
		t.Fatalf("非 Linux 平台应显式跳过而非判红，实得 %v", err)
	}
}

// TestVerdictNeverSilentSkip 跳过必须带理由（不许静默跳过）。
func TestVerdictNeverSilentSkip(t *testing.T) {
	res := probeResult{OS: "darwin", Supported: false}
	// SkipReason 为空 + Supported=false ⇒ 落到「Linux 上能力缺失」分支 ⇒ 判红。
	// 即：想跳过就必须说清为什么，否则会被当成环境回归。
	if err := verdict(res); err == nil {
		t.Fatal("无理由的跳过必须被判红（静默跳过会让「无声消失」复发）")
	}
}

// TestProbeNoMemoryController 缺 memory 控制器 ⇒ 不支持，且点名缺失特征。
func TestProbeNoMemoryController(t *testing.T) {
	fs := &fakeFS{controllers: "cpu io pids"}
	res := probeOn(fs, "linux")
	if res.Supported {
		t.Fatal("无 memory 控制器时不得判为支持")
	}
	if len(res.MissingFeatures) == 0 {
		t.Error("必须点名缺失特征")
	}
	if len(res.Notes) == 0 {
		t.Error("必须给出可读的 Notes")
	}
	if err := verdict(res); err == nil {
		t.Error("缺 memory 控制器必须判红")
	}
}

// TestProbeMakeSubCgroupFails 建不出子 cgroup ⇒ 不支持（失败面与上一条不同）。
func TestProbeMakeSubCgroupFails(t *testing.T) {
	fs := &fakeFS{controllers: "cpu memory io", makeErr: errors.New("EPERM")}
	res := probeOn(fs, "linux")
	if res.Supported {
		t.Fatal("建不出子 cgroup 时不得判为支持")
	}
	if res.SubCgroupMade {
		t.Error("建子 cgroup 失败时不得声称建出过")
	}
	if err := verdict(res); err == nil {
		t.Error("建不出子 cgroup 必须判红")
	}
}

// TestProbeWriteMemoryMaxFails 写不进 memory.max ⇒ 不支持。
func TestProbeWriteMemoryMaxFails(t *testing.T) {
	fs := &fakeFS{controllers: "cpu memory io", writeErr: errors.New("EROFS")}
	res := probeOn(fs, "linux")
	if res.Supported {
		t.Fatal("写不进 memory.max 时不得判为支持")
	}
	if res.MemoryMaxWrote {
		t.Error("写失败时不得声称写进过")
	}
	if err := verdict(res); err == nil {
		t.Error("写不进 memory.max 必须判红")
	}
}

// TestProbeReadBackMismatch 读回值与写入值不一致 ⇒ 不支持（读回不可信）。
func TestProbeReadBackMismatch(t *testing.T) {
	fs := &fakeFS{controllers: "cpu memory io", readBack: "max"}
	res := probeOn(fs, "linux")
	if res.Supported {
		t.Fatal("读回与写入不一致时不得判为支持")
	}
	if !strings.Contains(strings.Join(res.Notes, " "), "读回") {
		t.Errorf("Notes 必须说明读回不一致，实得 %v", res.Notes)
	}
}

// TestProbeSuccessPath 全程成功 ⇒ 支持，且留下可核对的中间事实。
func TestProbeSuccessPath(t *testing.T) {
	fs := &fakeFS{controllers: "cpu memory io", selfCgroup: "0::/user.slice"}
	res := probeOn(fs, "linux")
	if !res.Supported {
		t.Fatalf("能力齐备时应判为支持，Notes=%v Missing=%v", res.Notes, res.MissingFeatures)
	}
	if !res.SubCgroupMade || !res.MemoryMaxWrote {
		t.Error("支持时必须留下「建出过子 cgroup」与「写进过 memory.max」两个事实")
	}
	if len(fs.writes) == 0 {
		t.Error("必须真的写过 memory.max")
	}
	if len(fs.removed) == 0 {
		t.Error("建出来的子 cgroup 必须被清理")
	}
}

// TestProbeResultShape 探针结果必须把「跳过」与「不支持」区分开。
//
// 两种情形的处置完全不同：
//   - SkipReason 非空 ⇒ 非 Linux 平台 ⇒ 显式跳过（不是失败）；
//   - SkipReason 为空且 Supported=false ⇒ Linux 上能力缺失 ⇒ **环境回归**，判红。
//
// 若两者被合并成同一个返回值，CI 就无法区分「本该跳过」与「环境坏了」。
func TestProbeResultShape(t *testing.T) {
	res := probe()
	if res.SkipReason != "" {
		// 非 Linux：必须说清为什么跳过，且不得声称「支持」。
		if res.Supported {
			t.Fatalf("跳过的形态不得同时声称 supported=true（skipReason=%q）", res.SkipReason)
		}
		if !strings.Contains(res.SkipReason, "linux") {
			t.Errorf("跳过理由必须点明平台前提，实得 %q", res.SkipReason)
		}
		return
	}
	// Linux：跳过理由必须为空（否则「Linux 上能力缺失」会被伪装成「平台不适用」）。
	if res.SkipReason != "" {
		t.Fatalf("Linux 上不得有跳过理由（会把环境回归伪装成平台不适用）：%q", res.SkipReason)
	}
	if res.Supported {
		// 支持 ⇒ 必须有可核对的中间事实（不是凭空返回 true）。
		if !res.SubCgroupMade {
			t.Error("supported=true 但没建出子 cgroup ⇒ 结论无事实支撑")
		}
		if !res.MemoryMaxWrote {
			t.Error("supported=true 但没写进 memory.max ⇒ 结论无事实支撑")
		}
		if res.MemoryMaxRead == "" {
			t.Error("supported=true 但 memory.max 读回为空 ⇒ 结论无事实支撑")
		}
		return
	}
	// 不支持（Linux 上的环境回归）：必须**点名缺了哪一项**，
	// 不能只说「不支持」——「建不出子 cgroup」与「没有 memory 控制器」
	// 是两种不同的失败面，处置方向不同。
	if len(res.MissingFeatures) == 0 {
		t.Error("supported=false 时必须点名缺失特征（MissingFeatures），不能只给结论")
	}
	if len(res.Notes) == 0 {
		t.Error("supported=false 时必须给出可读的 Notes（失败原因要给人看）")
	}
}

// TestReadTrimMissingPath 读不存在的文件必须返回空串而不是 panic ——
// 探针在「环境压根没有 cgroup」时必须能安静地报「不支持」。
func TestReadTrimMissingPath(t *testing.T) {
	if got := readTrim("/definitely/not/exists/cgroup.controllers"); got != "" {
		t.Errorf("读不存在的路径应返回空串，实得 %q", got)
	}
}

// TestRealFSReadTrimWriteRemove realFS 的文件系统操作必须真跑一遍——
// 它们是「生产路径」的唯一实现，用假实现覆盖它们等于没覆盖。
func TestRealFSReadTrimWriteRemove(t *testing.T) {
	dir := t.TempDir()
	fs := realFS{}

	path := filepath.Join(dir, "probe.txt")
	if err := fs.writeFile(path, []byte("  hello  \n"), 0o600); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	if got := fs.readTrim(path); got != "hello" {
		t.Errorf("读回应去掉首尾空白，实得 %q", got)
	}
	if got := fs.readTrim(filepath.Join(dir, "nope.txt")); got != "" {
		t.Errorf("读不存在文件应返回空串，实得 %q", got)
	}
	if err := fs.removeAll(dir); err != nil {
		t.Errorf("清理失败: %v", err)
	}
}

// TestMakeSubCgroupReal 建子 cgroup 的真实路径：能建出来时路径必须在
// cgroup 根下，且真的存在；建不出来时必须**带原因**返回（不是静默）。
//
// 非 linux 或当前环境建不出子 cgroup（容器里没委派 memory 控制器）⇒
// 只校验「失败时带原因」，成功时校验路径形态。
func TestMakeSubCgroupReal(t *testing.T) {
	dir, made, err := makeSubCgroup()
	if err != nil {
		if made {
			t.Errorf("失败时不得声称建出过（made=true）")
		}
		if err.Error() == "" {
			t.Error("失败必须带原因（空错误会让「建不出」与「没试」分不清）")
		}
		return
	}
	if !made {
		t.Error("无错误时必须声称建出过")
	}
	if !strings.HasPrefix(dir, "/sys/fs/cgroup") {
		t.Errorf("子 cgroup 必须建在 cgroup 根下，实得 %q", dir)
	}
	if _, statErr := os.Stat(dir); statErr != nil {
		t.Errorf("建出来的子 cgroup 应真实存在: %v", statErr)
	}
	_ = os.RemoveAll(dir)
}

// TestOwnCgroupDir 统一层级行的解析必须**逐行**找「0::」前缀——
// /proc/self/cgroup 可能有多行（v1 与 v2 混用），只有「0::」那行是 cgroup v2 的。
//
// 第一版探针用「第一个冒号后的段」解析 ⇒ 在多行文件上会取错行 ⇒ 建子组
// 找错父目录 ⇒ 假红（2026-12-08 CI 实测形态）。
func TestOwnCgroupDir(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "统一层级行",
			in:   "0::/user.slice/user-0.slice\n",
			want: "/sys/fs/cgroup/user.slice/user-0.slice",
		},
		{
			name: "多行时取 0:: 那行",
			in:   "3:cpu:/some/v1/path\n0::/user.slice/session-1.scope\n",
			want: "/sys/fs/cgroup/user.slice/session-1.scope",
		},
		{
			name: "根层级不产出目录",
			in:   "0::/\n",
			want: "",
		},
		{
			name: "无统一层级行",
			in:   "3:cpu:/only/v1\n",
			want: "",
		},
	}
	for _, c := range cases {
		if got := ownCgroupDir(c.in); got != c.want {
			t.Errorf("%s：ownCgroupDir(%q) = %q，期望 %q", c.name, c.in, got, c.want)
		}
	}
}

// TestCgroupCandidatesOrder 候选顺序：**进程自己的 cgroup 优先，根层级兜底**。
//
// 为什么（2026-12-08 CI 实测）：非特权宿主恰恰能在自己所在的 cgroup 之下建
// 子组（该层级委派了 memory 控制器），而统一层级根对非特权用户不可写。
// ⇒ 探针若只试根，会在正常环境上**假红**（比被检对象 ptc 判得更窄）。
func TestCgroupCandidatesOrder(t *testing.T) {
	got := cgroupCandidates("0::/user.slice/session-1.scope\n")
	if len(got) != 2 {
		t.Fatalf("候选数应为 2（自己的 cgroup + 根），实得 %d：%v", len(got), got)
	}
	if got[0] != "/sys/fs/cgroup/user.slice/session-1.scope" {
		t.Errorf("第一个候选必须是进程自己的 cgroup，实得 %q", got[0])
	}
	if got[1] != cgroupRoot {
		t.Errorf("第二个候选必须是统一层级根，实得 %q", got[1])
	}
	// 无统一层级行时只剩根。
	got2 := cgroupCandidates("3:cpu:/v1\n")
	if len(got2) != 1 || got2[0] != cgroupRoot {
		t.Errorf("无统一层级行时只应剩根候选，实得 %v", got2)
	}
}
