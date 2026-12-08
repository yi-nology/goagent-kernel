// capabilityprobe 的判据自测（issue #606）。
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oekit/pkg/errors"
)

type fakeFS struct {
	controllers string
	selfCgroup  string
	makeErr     error
	writeErr    error
	readBack    string
	reads       []string
	writes      []string
	removed     []string
}

func (f *fakeFS) readTrim(p string) string {
	f.reads = append(f.reads, p)
	switch {
	case strings.HasSuffix(p, "/cgroup.controllers"):
		return f.controllers
	case strings.HasSuffix(p, "/self/cgroup"):
		return f.selfCgroup
	case strings.HasSuffix(p, "/memory.max"):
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

func (f *fakeFS) writeFile(p string, _ []byte, _ os.FileMode) error {
	f.writes = append(f.writes, p)
	return f.writeErr
}

func (f *fakeFS) removeAll(p string) error {
	f.removed = append(f.removed, p)
	return nil
}

// TestVerdictStrictRedOnLinuxCapabilityLoss 严格档下 Linux 能力缺失必须判红；
// 常规档下（容器化 runner）两端一致则透明上报并放行。
func TestVerdictStrictRedOnLinuxCapabilityLoss(t *testing.T) {
	res := probeResult{
		OS:              "linux",
		Supported:       false,
		PTCSupported:    false,
		Controllers:     "cpu io pids",
		MissingFeatures: []string{"cgroup.controllers 无 memory 控制器"},
	}
	err := verdict(res, true)
	if err == nil {
		t.Fatal("严格档下 Linux 能力缺失必须判红")
	}
	if !strings.Contains(err.Error(), "环境回归") || !strings.Contains(err.Error(), "memory 控制器") {
		t.Errorf("判红文案应点明环境回归与缺失特征，实得 %q", err.Error())
	}
	if err := verdict(res, false); err != nil {
		t.Fatalf("常规档下容器化 runner 两端一致应放行透明上报，实得 %v", err)
	}
}

// TestVerdictRedOnPTCMismatch 独立探针与 ptc.MemoryLimitSupported() 结论漂移时，
// 无论常规档还是严格档一律判红。
func TestVerdictRedOnPTCMismatch(t *testing.T) {
	for _, strict := range []bool{false, true} {
		res := probeResult{OS: "linux", Supported: false, PTCSupported: true}
		err := verdict(res, strict)
		if err == nil || !strings.Contains(err.Error(), "不一致") {
			t.Fatalf("strict=%v：探针与 ptc 结论不一致必须判红，实得 %v", strict, err)
		}
	}
}

func TestVerdictGreenOnSupported(t *testing.T) {
	res := probeResult{
		OS:             "linux",
		Supported:      true,
		PTCSupported:   true,
		SubCgroupMade:  true,
		MemoryMaxWrote: true,
		MemoryMaxRead:  "1073741824",
	}
	for _, strict := range []bool{false, true} {
		if err := verdict(res, strict); err != nil {
			t.Fatalf("strict=%v：能力成立且一致应判绿，实得 %v", strict, err)
		}
	}
}

func TestVerdictSkipAndNoSilentSkip(t *testing.T) {
	skip := probeResult{
		OS:         "windows",
		Supported:  false,
		SkipReason: "仅 linux 有 cgroup v2 的 memory.max 等价物（本平台 windows）",
	}
	if err := verdict(skip, true); err != nil {
		t.Fatalf("非 Linux 显式跳过应放行，实得 %v", err)
	}
	contradict := skip
	contradict.Supported = true
	if err := verdict(contradict, false); err == nil {
		t.Fatal("跳过形态同时声称 supported=true 必须判红")
	}
	silent := probeResult{OS: "darwin", Supported: false}
	if err := verdict(silent, false); err == nil {
		t.Fatal("非 Linux 无理由静默跳过必须判红")
	}
}

func TestProbePaths(t *testing.T) {
	res := probeOn(&fakeFS{controllers: "cpu io pids"}, "linux")
	if res.Supported || len(res.MissingFeatures) == 0 || verdict(res, true) == nil {
		t.Fatalf("缺 memory 控制器应判不支持且严格档判红: %+v", res)
	}
	res = probeOn(&fakeFS{controllers: "cpu memory io", makeErr: errors.New("EPERM")}, "linux")
	if res.Supported || res.SubCgroupMade || verdict(res, true) == nil {
		t.Fatalf("建子 cgroup 失败应判不支持且严格档判红: %+v", res)
	}
	res = probeOn(&fakeFS{controllers: "cpu memory io", writeErr: errors.New("EROFS")}, "linux")
	if res.Supported || res.MemoryMaxWrote || verdict(res, true) == nil {
		t.Fatalf("写 memory.max 失败应判不支持且严格档判红: %+v", res)
	}
	res = probeOn(&fakeFS{controllers: "cpu memory io", readBack: "max"}, "linux")
	if res.Supported || !strings.Contains(strings.Join(res.Notes, " "), "读回") {
		t.Fatalf("读回不一致应判不支持并留说明: %+v", res)
	}
	fs := &fakeFS{controllers: "cpu memory io", selfCgroup: "0::/user.slice"}
	res = probeOn(fs, "linux")
	res.PTCSupported = true
	if !res.Supported || !res.SubCgroupMade || !res.MemoryMaxWrote || len(fs.removed) == 0 || verdict(res, true) != nil {
		t.Fatalf("全程成功应判支持并清理临时目录: %+v", res)
	}
	res = probeOn(&fakeFS{}, "darwin")
	if res.Supported || res.SkipReason == "" || verdict(res, true) != nil {
		t.Fatalf("非 Linux 应显式跳过: %+v", res)
	}
}

func TestOwnCgroupDirAndCandidatesOrder(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"统一层级行", "0::/user.slice/user-0.slice\n", "/sys/fs/cgroup/user.slice/user-0.slice"},
		{"多行时取 0:: 那行", "3:cpu:/some/v1/path\n0::/user.slice/session-1.scope\n", "/sys/fs/cgroup/user.slice/session-1.scope"},
		{"根层级不产出目录", "0::/\n", ""},
		{"无统一层级行", "3:cpu:/only/v1\n", ""},
	}
	for _, c := range cases {
		if got := ownCgroupDir(c.in); got != c.want {
			t.Errorf("%s：ownCgroupDir(%q) = %q，期望 %q", c.name, c.in, got, c.want)
		}
	}
	got := cgroupCandidates("0::/user.slice/session-1.scope\n")
	if len(got) != 2 || got[0] != "/sys/fs/cgroup/user.slice/session-1.scope" || got[1] != cgroupRoot {
		t.Fatalf("候选顺序错误，实得 %v", got)
	}
	got2 := cgroupCandidates("3:cpu:/v1\n")
	if len(got2) != 1 || got2[0] != cgroupRoot {
		t.Fatalf("无统一层级行时只应剩根候选，实得 %v", got2)
	}
}

func TestProbeResultShape(t *testing.T) {
	res := probe()
	if err := verdict(res, false); err != nil {
		t.Fatalf("本机常规档探测必须自洽（与 ptc.MemoryLimitSupported 一致），实得 %v", err)
	}
	if res.SkipReason != "" {
		if res.Supported || !strings.Contains(res.SkipReason, "linux") {
			t.Fatalf("非 Linux 跳过形态异常: %+v", res)
		}
		return
	}
	if res.Supported && (!res.SubCgroupMade || !res.MemoryMaxWrote || res.MemoryMaxRead == "") {
		t.Fatalf("supported=true 必须有完整中间事实: %+v", res)
	}
	if !res.Supported && (len(res.MissingFeatures) == 0 || len(res.Notes) == 0) {
		t.Fatalf("supported=false 必须点名缺失特征与原因: %+v", res)
	}
}

func TestRealFSAndMakeSubCgroup(t *testing.T) {
	dir := t.TempDir()
	fs := realFS{}
	p := filepath.Join(dir, "probe.txt")
	if err := fs.writeFile(p, []byte("  hello  \n"), 0o600); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	if got := fs.readTrim(p); got != "hello" {
		t.Errorf("读回错: %q", got)
	}
	if got := fs.readTrim(filepath.Join(dir, "nope.txt")); got != "" {
		t.Errorf("读不存在文件应空: %q", got)
	}
	if err := fs.removeAll(dir); err != nil {
		t.Errorf("清理失败: %v", err)
	}
	sub, made, err := makeSubCgroup()
	if err != nil {
		if made || err.Error() == "" {
			t.Errorf("失败形态异常: made=%v err=%v", made, err)
		}
		return
	}
	if !made || !strings.HasPrefix(sub, "/sys/fs/cgroup") {
		t.Errorf("成功形态异常: made=%v dir=%q", made, sub)
	}
	_ = os.RemoveAll(sub)
}
