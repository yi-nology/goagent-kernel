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
// 判红逻辑原先写在 main 里 ⇒ 本机（macOS）永远走「跳过」分支 ⇒ 变异掉
// 「不支持 ⇒ 判红」那条规则后，自测**依然全绿** ⇒ 判据没牙齿。故把判定
// 抽成纯函数 verdict()，让「红的那一侧」在本机也可被验（下面的用例用构造的
// probeResult 直接喂给 verdict，不依赖本机环境）。
package main

import (
	"strings"
	"testing"
)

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
