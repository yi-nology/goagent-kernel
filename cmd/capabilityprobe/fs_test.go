// capabilityprobe 的文件系统面自测：真文件系统 / 真 cgroup 定位。
//
// 这一面不能只用假实现覆盖——假实现覆盖的是「判据逻辑」，而真实现才是
// 「生产路径」的唯一实现（对着假 cgroup 判，等于没判）。
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
//
// 期望值用 **POSIX 形态**（path.Join 语义）：cgroup 路径与宿主平台无关 ⇒
// 期望值若按 filepath.Join 算，Windows 上会变成反斜杠形态 ⇒ windows job 红。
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
