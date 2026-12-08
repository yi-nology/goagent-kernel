// capabilityprobe 的探测面自测（issue #606）。
//
// # 为什么探针自己也要有测试
//
// 探针是**判据**（判 CI 环境有没有内存兜底能力）。判据自己有三条失效路径：
//
//  1. **恒绿**：无论环境如何都返回 supported=true ⇒ 能力缺失时也不报 ⇒
//     「无声消失」的病灶原封不动地被搬到新位置；
//  2. **恒红**：无论环境如何都返回 false ⇒ CI 立刻全红 ⇒ 门禁被绕过；
//  3. **判据失能**：基线输入面缺失 / 登记面缺失 ⇒ 「能力从有变无」永远判不出来
//     ⇒ 门禁看起来在，其实在任何输入下都不会红。
//
// ⇒ 自测必须能证明「判据对**输入**敏感」，而不是「判据跑完了」。
//
// # 曾经的失效形态（2026-12-08 自测时实测）
//
// 判红逻辑原先写在 `main` 里 ⇒ 本机（macOS）永远走「跳过」分支 ⇒ 变异掉
// 「不支持 ⇒ 判红」那条规则后，自测**依然全绿**（假绿）。修法：把判定
// 抽成纯函数 `judge()`（见 verdict_test.go），并把**基线文件路径做成参数**
// ——用例可以喂临时基线文件，把五种输入面逐一走一遍。
//
// 同理，探测逻辑原先写死系统调用 ⇒ 「能力缺失」那三条分支在任何机器上
// 都跑不到 ⇒ 用例覆盖不到 ⇒ 覆盖门禁（逐包 70% 下限）直接判红。修法：
// 把文件系统操作抽成 `fsOps` 依赖点，用假实现把三条失败分支逐一走一遍。
package main

import (
	"errors"
	"os"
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
	if len(res.MissingFeatures) == 0 {
		t.Error("建不出子 cgroup 必须点名缺失特征")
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
	if len(res.MissingFeatures) == 0 {
		t.Error("写不进 memory.max 必须点名缺失特征")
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

// TestProbeSkipsOnNonLinux 非 Linux ⇒ 显式跳过（带理由），不得声称支持。
func TestProbeSkipsOnNonLinux(t *testing.T) {
	fs := &fakeFS{controllers: "cpu memory io"}
	res := probeOn(fs, "windows")
	if res.SkipReason == "" {
		t.Fatal("非 Linux 必须有跳过理由")
	}
	if res.Supported {
		t.Fatal("跳过的形态不得同时声称 supported=true")
	}
	if !strings.Contains(res.SkipReason, "linux") {
		t.Errorf("跳过理由必须点明平台前提，实得 %q", res.SkipReason)
	}
}

// TestProbeResultShape 探针结果必须把「跳过」与「不支持」区分开。
//
// 两种情形的处置完全不同：
//   - SkipReason 非空 ⇒ 非 Linux 平台 ⇒ 显式跳过（不是失败）；
//   - SkipReason 为空且 Supported=false ⇒ Linux 上能力缺失 ⇒ 已知平台限制
//     （显式告警）或能力回归（基线对账判红）。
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
	// 不支持（Linux 上的能力缺失）：必须**点名缺了哪一项**，
	// 不能只说「不支持」——「建不出子 cgroup」与「没有 memory 控制器」
	// 是两种不同的失败面，处置方向不同。
	if len(res.MissingFeatures) == 0 {
		t.Error("supported=false 时必须点名缺失特征（MissingFeatures），不能只给结论")
	}
	if len(res.Notes) == 0 {
		t.Error("supported=false 时必须给出可读的 Notes（失败原因要给人看）")
	}
}
