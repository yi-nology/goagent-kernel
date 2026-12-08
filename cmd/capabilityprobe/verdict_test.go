// capabilityprobe 的判定面自测（issue #606）。
//
// 判定被抽成纯函数 `judge(res, baselineFile, strict)`，并把**基线文件路径做成
// 参数** ——这样「基线说有、现在探测说没有 ⇒ 判红」这条规则在本机（macOS）也可
// 被验；strict 档则是特权验收机的口径。
//
// # 为什么必须这样拆
//
// 判定原先写在 `main` 里 ⇒ 本机永远走「跳过」分支 ⇒ 变异掉判红逻辑后自测
// **依然全绿**（假绿）⇒ 判据没有牙齿。⇒ 判定必须是能被喂输入的纯函数。
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeBaseline 写一份临时基线文件，返回其路径。
func writeBaseline(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "capability-baseline.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("写基线文件失败: %v", err)
	}
	return path
}

// unsupportedProbeResult 一份「Linux 上能力缺失」的探测结果（探针与 ptc 一致）。
func unsupportedProbeResult() probeResult {
	return probeResult{
		OS:              "linux",
		Supported:       false,
		PTCSupported:    false,
		Controllers:     "cpu io pids",
		MissingFeatures: []string{"cgroup.controllers 无 memory 控制器"},
		Notes:           []string{"委派的控制器里没有 memory"},
	}
}

// TestJudgeGreenOnSupported 能力成立时判绿（判据不能恒红）。
func TestJudgeGreenOnSupported(t *testing.T) {
	res := probeResult{
		OS:             "linux",
		Supported:      true,
		PTCSupported:   true,
		SubCgroupMade:  true,
		MemoryMaxWrote: true,
		MemoryMaxRead:  "1073741824",
	}
	for _, strict := range []bool{false, true} {
		j := judge(res, writeBaseline(t, "memory_max_cgroup: true\n"), strict)
		if j.Red != nil {
			t.Fatalf("strict=%v：能力成立且一致应判绿，实得 %v", strict, j.Red)
		}
	}
}

// TestJudgeRedOnPTCMismatch 独立探针 ↔ ptc 结论不一致 ⇒ 判红（被检对象漂移）。
//
// 这一条是「交叉对账」的红线：探针判有能力、ptc 判没能力（或反过来）⇒ 被检
// 对象的探测逻辑漂移了 ⇒ 它判错时会带着用例一起判错 ⇒ 一致地错 ⇒ 无信号。
func TestJudgeRedOnPTCMismatch(t *testing.T) {
	for _, strict := range []bool{false, true} {
		res := probeResult{OS: "linux", Supported: false, PTCSupported: true}
		j := judge(res, writeBaseline(t, "memory_max_cgroup: false\n"), strict)
		if j.Red == nil || !strings.Contains(j.Red.Error(), "不一致") {
			t.Fatalf("strict=%v：探针与 ptc 结论不一致必须判红，实得 %v", strict, j.Red)
		}
	}
}

// TestJudgeSkipAndNoSilentSkip 跳过必须带理由；无理由的跳过即静默跳过 ⇒ 判红。
func TestJudgeSkipAndNoSilentSkip(t *testing.T) {
	skip := probeResult{
		OS:         "windows",
		Supported:  false,
		SkipReason: "仅 linux 有 cgroup v2 的 memory.max 等价物（本平台 windows）",
	}
	j := judge(skip, "", true)
	if j.Red != nil {
		t.Fatalf("非 Linux 显式跳过应放行，实得 %v", j.Red)
	}
	if len(j.Notes) == 0 {
		t.Fatal("跳过必须留下可读的理由（Notes）")
	}
	contradict := skip
	contradict.Supported = true
	if j := judge(contradict, "", false); j.Red == nil {
		t.Fatal("跳过形态同时声称 supported=true 必须判红")
	}
	silent := probeResult{OS: "darwin", Supported: false}
	if j := judge(silent, "", false); j.Red == nil {
		t.Fatal("非 Linux 无理由静默跳过必须判红")
	}
}

// TestJudgeStrictRedOnLinuxCapabilityLoss 严格档下能力缺失必须判红。
//
// 严格档是**特权 Linux 验收机**的口径：那里必须真能建出带 memory.max 的
// 子 cgroup，否则「内存兜底」这条机制压根没被验过。
func TestJudgeStrictRedOnLinuxCapabilityLoss(t *testing.T) {
	res := unsupportedProbeResult()
	j := judge(res, writeBaseline(t, "memory_max_cgroup: false\n"), true)
	if j.Red == nil {
		t.Fatal("严格档下 Linux 能力缺失必须判红")
	}
	if !strings.Contains(j.Red.Error(), "环境回归") {
		t.Errorf("判红文案应点明环境回归，实得 %q", j.Red.Error())
	}
	if !strings.Contains(j.Red.Error(), "memory 控制器") {
		t.Errorf("判红文案应点名缺失特征，实得 %q", j.Red.Error())
	}
}

// TestJudgeGreenOnKnownPlatformLimit 「已知平台限制」的能力缺失**不判红**。
//
// # 为什么（2026-12-08 CI 实测后的修正）
//
// 第一版把能力缺失判成硬红 ⇒ 托管 runner 上立刻红 ⇒ CI 永久红 ⇒ 门禁被
// 整体绕过 ⇒ 比「静默跳过」更坏。
//
// 而托管 runner 建不出带 memory.max 的子 cgroup 是**已知的平台事实**
// （基线 docs/capability-baseline.yaml 登记 memory_max_cgroup: false）⇒
// 不该判红。⇒ 能力缺失走**显式告警**（结论在 CI 日志里醒目可见），
// 而「能力从有变无」才是回归（由基线对账判红，见下一用例）。
func TestJudgeGreenOnKnownPlatformLimit(t *testing.T) {
	j := judge(unsupportedProbeResult(), writeBaseline(t, "memory_max_cgroup: false\n"), false)
	if j.Red != nil {
		t.Fatalf("已知平台限制（基线登记 false）不该判红，实得 %v", j.Red)
	}
	if len(j.Notes) == 0 {
		t.Fatal("已知平台限制必须留下显式告警（否则又变成无声消失）")
	}
}

// TestJudgeRedOnCapabilityRegression 「能力从有变无」必须判红。
//
// 这是本判据**唯一**的红线之一：基线登记本 CI 环境具备 memory_max_cgroup，
// 现在探测不到 ⇒ 环境回归（runner 底座变了 / 委派丢了）⇒ ptc 的两条 e2e
// 验收用例会静默跳过 ⇒ 门禁全绿但机制未验。
//
// 反向验证（变异）：把这里的基线内容从 true 改成 false ⇒ 本用例必须红
// ——否则「判红逻辑被改坏」就没人发现。
func TestJudgeRedOnCapabilityRegression(t *testing.T) {
	j := judge(unsupportedProbeResult(), writeBaseline(t, "memory_max_cgroup: true\n"), false)
	if j.Red == nil {
		t.Fatal("基线登记具备、现在探测不到 ⇒ 必须判红（能力回归）")
	}
	msg := j.Red.Error()
	if !strings.Contains(msg, "能力回归") {
		t.Errorf("判红文案必须点明这是能力回归，实得 %q", msg)
	}
	if !strings.Contains(msg, "cgroup.controllers 无 memory 控制器") {
		t.Errorf("判红文案必须点名缺失特征，实得 %q", msg)
	}
}

// TestJudgeRedWhenBaselineFileMissing 基线文件找不到 ⇒ 判红。
//
// 「没登记」不等于「没承诺过」——这里恰恰相反：**基线文件是判据的输入面**，
// 找不到它 ⇒ 「能力从有变无」永远判不出来 ⇒ 判据失能 ⇒ 失能不能变成绿。
func TestJudgeRedWhenBaselineFileMissing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "not-there.yaml")
	j := judge(unsupportedProbeResult(), missing, false)
	if j.Red == nil {
		t.Fatal("基线文件缺失 ⇒ 判据失能 ⇒ 必须判红（不能变成绿）")
	}
	if !strings.Contains(j.Red.Error(), "基线") {
		t.Errorf("判红文案必须点明是基线输入面缺失，实得 %q", j.Red.Error())
	}
}

// TestJudgeRedWhenBaselineUnreadable 基线文件不可读 ⇒ 判红（同上）。
func TestJudgeRedWhenBaselineUnreadable(t *testing.T) {
	// 目录当文件读 ⇒ 读失败（不是「不存在」）——两种失能面都必须判红。
	dir := t.TempDir()
	j := judge(unsupportedProbeResult(), dir, false)
	if j.Red == nil {
		t.Fatal("基线文件不可读 ⇒ 判据失能 ⇒ 必须判红")
	}
	if !strings.Contains(j.Red.Error(), "不可读") {
		t.Errorf("判红文案必须点明是基线不可读，实得 %q", j.Red.Error())
	}
}

// TestJudgeRedWhenCapabilityNotRegistered 基线在、但没登记该能力 ⇒ 判红。
//
// 这是「登记面缺失」：文件在 ⇒ 读得到 ⇒ 但 memory_max_cgroup 没登记 ⇒
// 「能力从有变无」这条规则永远匹配不上 ⇒ 门禁看起来在、其实不会红。
func TestJudgeRedWhenCapabilityNotRegistered(t *testing.T) {
	j := judge(unsupportedProbeResult(), writeBaseline(t, "other_capability: true\n"), false)
	if j.Red == nil {
		t.Fatal("基线未登记 memory_max_cgroup ⇒ 登记面缺失 ⇒ 必须判红")
	}
	if !strings.Contains(j.Red.Error(), "未登记") {
		t.Errorf("判红文案必须点明是登记面缺失，实得 %q", j.Red.Error())
	}
}

// TestJudgeNeverSilentSkip 「跳过」必须**带理由**——无理由的跳过等于静默跳过，
// 而静默跳过正是「无声消失」复发的那条路。
//
// 口径：Linux 上探测不到能力 ⇒ SkipReason 必须为空（否则「能力缺失」会被
// 伪装成「平台不适用」），而 MissingFeatures 与 Notes 必须非空 ⇒ 结论仍然
// 是「看得见的」。
func TestJudgeNeverSilentSkip(t *testing.T) {
	fs := &fakeFS{controllers: "cpu io pids"}
	res := probeOn(fs, "linux")
	if res.SkipReason != "" {
		t.Fatalf("Linux 上不得有跳过理由（会把环境回归伪装成平台不适用）：%q", res.SkipReason)
	}
	if len(res.MissingFeatures) == 0 {
		t.Fatal("能力缺失必须留下缺失特征（否则与静默跳过无异）")
	}
	if len(res.Notes) == 0 {
		t.Fatal("能力缺失必须留下可读的原因（Notes）")
	}
	// 结论仍须可见：已知平台限制 ⇒ 绿，但必须带一条告警说明。
	j := judge(res, writeBaseline(t, "memory_max_cgroup: false\n"), false)
	if j.Red != nil {
		t.Fatalf("已知平台限制不该判红，实得 %v", j.Red)
	}
	if len(j.Notes) == 0 {
		t.Fatal("已知平台限制必须留下显式告警（否则等于无声消失）")
	}
}

// TestJudgeNotesWhenSupportedButBaselineFalse 能力成立但基线还写着 false ⇒
// 提示可以更新基线（能力新增不是回归 ⇒ 不判红）。
func TestJudgeNotesWhenSupportedButBaselineFalse(t *testing.T) {
	res := probeResult{OS: "linux", Supported: true, PTCSupported: true, SubCgroupMade: true, MemoryMaxWrote: true, MemoryMaxRead: "1073741824"}
	j := judge(res, writeBaseline(t, "memory_max_cgroup: false\n"), false)
	if j.Red != nil {
		t.Fatalf("能力新增不是回归，不该判红，实得 %v", j.Red)
	}
	if len(j.Notes) == 0 {
		t.Fatal("基线与实测不一致时必须留下提示（否则基线会长期失真）")
	}
	if !strings.Contains(strings.Join(j.Notes, " "), "基线") {
		t.Errorf("提示必须点明是基线需要更新，实得 %v", j.Notes)
	}
}

// TestResolveBaselineFileFindsRepoBaseline 基线文件必须能在仓里被找到。
//
// 这是「判据输入面」的自证：基线文件被挪走/改名 ⇒ resolveBaselineFile 返回空
// ⇒ judge 判红（输入面缺失）⇒ 门禁失能会被当场抓住，而不是静默变成恒绿。
func TestResolveBaselineFileFindsRepoBaseline(t *testing.T) {
	// 测试跑在包目录 ⇒ 仓库根在两级之上。
	t.Chdir(filepath.Join("..", ".."))
	got := resolveBaselineFile()
	if got == "" {
		t.Fatal("仓库内必须能找到能力基线文件（否则 judge 会判红「输入面缺失」）")
	}
	if filepath.Base(filepath.Dir(got)) != "docs" || filepath.Base(got) != "capability-baseline.yaml" {
		t.Errorf("基线文件路径形态不对，实得 %q", got)
	}
}

// TestResolveBaselineFileNotFound 仓外找不到基线 ⇒ 返回空（由 judge 判红）。
func TestResolveBaselineFileNotFound(t *testing.T) {
	t.Chdir(t.TempDir())
	if got := resolveBaselineFile(); got != "" {
		t.Errorf("仓外不应找到基线文件，实得 %q", got)
	}
}

// TestRepoBaselineRegistersCapability 仓内基线必须登记 memory_max_cgroup。
//
// 「登记面缺失」是判据失能的一种（见 TestJudgeRedWhenCapabilityNotRegistered）。
// 而仓内这份基线是**实测事实**（托管 runner 建不出带 memory.max 的子 cgroup）
// ⇒ 它必须一直在那儿登记着；哪天有人把它删了，下一个用例就会判红 ⇒
// 「能力从有变无」永远判不出来。
func TestRepoBaselineRegistersCapability(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))
	path := resolveBaselineFile()
	if path == "" {
		t.Fatal("仓内基线文件必须存在")
	}
	baseline, err := readBaseline(path)
	if err != nil {
		t.Fatalf("读仓内基线失败: %v", err)
	}
	v, ok := baseline["memory_max_cgroup"]
	if !ok {
		t.Fatal("仓内基线必须登记 memory_max_cgroup（否则登记面缺失 ⇒ 判据失能）")
	}
	// 当前实测事实是「托管 runner 建不出」⇒ 登记 false。
	// 若哪天换到能建的 runner，改成 true 是对的（能力新增不是回归），
	// 但那时 judge 会在能力消失时判红——这正是这条登记存在的意义。
	if v {
		t.Log("基线登记 memory_max_cgroup=true：当前环境应能建出子 cgroup（能力新增不判红）")
	}
}

// TestReadBaselineParses 基线解析：注释、空行、无冒号行都被跳过。
func TestReadBaselineParses(t *testing.T) {
	path := writeBaseline(t, "# 注释\n\nnot-a-pair\nmemory_max_cgroup: true\nother_cap: false\n")
	baseline, err := readBaseline(path)
	if err != nil {
		t.Fatalf("读基线失败: %v", err)
	}
	if len(baseline) != 2 {
		t.Errorf("应解析出 2 项能力，实得 %d：%v", len(baseline), baseline)
	}
	if !baseline["memory_max_cgroup"] {
		t.Error("memory_max_cgroup 应解析为 true")
	}
	if baseline["other_cap"] {
		t.Error("other_cap 应解析为 false")
	}
}

// TestReadBaselineMissingFile 基线读不到 ⇒ 返回错误（不是空表假装正常）。
func TestReadBaselineMissingFile(t *testing.T) {
	if _, err := readBaseline(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("读不存在的基线文件必须返回错误")
	}
}
