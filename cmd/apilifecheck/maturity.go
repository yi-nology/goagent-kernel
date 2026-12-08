// maturity.go —— docs/MATURITY.md 成熟度盘点面 ↔ 清单 Experimental 集合的对账
// （issue #525：机制成熟度管理）。
//
// # 这条判据补的是什么缺口
//
// 评审（2026-11-27 §3.3 问题一 / §3.4 方向三）：不是所有包都该同时进 Stable，
// 但「维持演进」不能变成「永远没人盘」。晋级判据从「一个 minor 无 breaking」
// 一维升到三维（无 breaking 窗口 + 真实宿主接入证据 + 真实故障测试证据），
// 三维的**机器可判半边**就落在这里：标了「晋级候选」的包，三个证据格必须
// 都非空——没有证据的晋级候选只是愿望。
//
// # 三条判据
//
//  1. **双向覆盖**：清单里每个 Experimental 包必须有盘点行；盘点行不许指向
//     非 Experimental 包（晋级成 Stable 后行要撤——行与级别同生命周期）。
//  2. **值域**：五分类（晋级候选 / 维持演进 / 待合并 / 待降级 / 待废弃），
//     依据格非空（没有依据的分类无从复核）。
//  3. **晋级三维证据**：分类 = 晋级候选 ⇒ breaking 窗口 / 宿主接入 / 故障测试
//     三格全非空且不是「—」——这是 api-compat.md 晋级条件的执行体。
//
// # 判定口径
//
// 判定口径见 docs/api-compat.md「晋级条件」节与 docs/MATURITY.md 开篇；
// 本文件只做解析与判定，读文件与装配在 run/checkAll。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// maturityName 成熟度盘点面（相对仓库根）。
const maturityName = "docs/MATURITY.md"

// 五分类值域。
const (
	classPromote = "晋级候选"
	classKeep    = "维持演进"
	classMerge   = "待合并"
	classDemote  = "待降级"
	classRetire  = "待废弃"
)

// maturityClasses 全量五分类（顺序供报告用）。
var maturityClasses = []string{classPromote, classKeep, classMerge, classDemote, classRetire}

// maturityUpdatedRe 抓盘点面版本戳行。
var maturityUpdatedRe = regexp.MustCompile(`(?m)^updated:\s*(\S+)\s*$`)

// maturityRow 盘点表一行。
type maturityRow struct {
	Pkg      string
	Class    string
	Breaking string // breaking 窗口（晋级候选必填）
	Adoption string // 宿主接入证据（晋级候选必填）
	Fault    string // 故障测试证据（晋级候选必填）
	Basis    string // 依据（全行必填）
}

// parseMaturity 把 docs/MATURITY.md 的盘点表解析成行集合。
//
// 解析错误（缺表 / 缺列 / 版本戳缺失）返回 error：那是「给不出结论」（退出码 2）。
func parseMaturity(body string) ([]maturityRow, string, error) {
	m := maturityUpdatedRe.FindStringSubmatch(body)
	if m == nil {
		return nil, "", fmt.Errorf("%s 找不到版本戳行（顶部须有一行 `updated: YYYY-MM-DD`）", maturityName)
	}
	header := "| pkg | 分类 | breaking 窗口 | 宿主接入 | 故障测试 | 依据 |"
	lines := strings.Split(body, "\n")
	idx := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == header {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, "", fmt.Errorf("%s 找不到盘点表（表头须逐字为：%s）", maturityName, header)
	}
	if idx+1 >= len(lines) || !strings.HasPrefix(strings.TrimSpace(lines[idx+1]), "|---") {
		return nil, "", fmt.Errorf("%s 盘点表头之后缺分隔行（|---| 形态）", maturityName)
	}
	var rows []maturityRow
	for i := idx + 2; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "|") {
			break
		}
		cells := splitMaturityRow(line)
		if len(cells) < 6 {
			return nil, "", fmt.Errorf("%s 盘点表行只有 %d 列（须 6 列：%s），行内容：%s",
				maturityName, len(cells), strings.Trim(header, "|"), line)
		}
		rows = append(rows, maturityRow{
			Pkg:      cells[0],
			Class:    cells[1],
			Breaking: cells[2],
			Adoption: cells[3],
			Fault:    cells[4],
			Basis:    cells[5],
		})
	}
	if len(rows) == 0 {
		return nil, "", fmt.Errorf("%s 盘点表一行都没有（表头下没有数据行）", maturityName)
	}
	return rows, m[1], nil
}

// splitMaturityRow 按 `|` 切一行（剥首尾空段）。
func splitMaturityRow(line string) []string {
	cells := strings.Split(line, "|")
	if len(cells) > 0 && strings.TrimSpace(cells[0]) == "" {
		cells = cells[1:]
	}
	if len(cells) > 0 && strings.TrimSpace(cells[len(cells)-1]) == "" {
		cells = cells[:len(cells)-1]
	}
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

// ── 1.0 收口台账（issue #630：v1.0 冻结集的前置台账）──
//
// 「1.0」此前只有一句显式不承诺（api-compat.md「到时候再定」）。本台账把
// 「哪些包必须进 1.0 冻结集 / 哪些明文留 Experimental / 哪些走合并降级废弃」
// 收成逐包收口清单，复用既有五分类与三维判据，不新造口径。三条判据：
//
//  1. **双向覆盖**：清单里每个 Experimental 包必须有台账行；台账行不许指向
//     非 Experimental 包（与盘点表同生命周期）；
//  2. **值域**：处置四值（晋级 / 明文留 / 待合并 / 待废弃）——「晋级候选」
//     是盘点表的分类，台账的处置是**决定**，值域分开（写错类别 = 收口意图
//     读不懂，不得静默降级成「不判」）；
//  3. **处置的证据/理由二选一硬性**：处置 = 晋级 ⇒ 三维证据格必须非空且非
//     「—」（与盘点表晋级候选同口径）；其余处置 ⇒ 理由格必须非空且非「—」
//     ——明文留不是「不用解释」，是把「1.0 后升级风险自负」说清楚的机会。
//
// 另与盘点表交叉核对：处置 = 晋级 ⇒ 盘点表分类必须是晋级候选（台账说晋级、
// 盘点说维持 = 两份登记面打架）；处置 = 待废弃 ⇒ 盘点表分类必须是待废弃。
// 冻结入口：本判定接在 checkMaturity 里（make unit / check 恒判），打 v1.x
// tag 的 CI run 因此必然过这道闸——不需要独立的版本触发器。
const freezeHeader = "| pkg | 1.0 处置 | 三维证据或理由 | 目标版本 | 负责判据 | 状态 |"

// 台账处置值域。
const (
	freezePromote = "晋级"
	freezeKeep    = "明文留"
	freezeMerge   = "待合并"
	freezeRetire  = "待废弃"
)

// freezeDispositions 台账处置全量值域（顺序供报告用）。
var freezeDispositions = []string{freezePromote, freezeKeep, freezeMerge, freezeRetire}

// freezeRow 台账一行。
type freezeRow struct {
	Pkg      string
	Disp     string // 1.0 处置
	Evidence string // 三维证据或理由（晋级须证据，其余须理由）
	Target   string // 目标版本
	Judge    string // 负责判据
	Status   string // 状态（open / 已收口）
}

// parseFreezeLedger 解析收口台账表（缺表 = 给不出结论：台账是冻结集的唯一
// 声明面，缺了它「1.0 收什么口」没人判）。
func parseFreezeLedger(body string) ([]freezeRow, error) {
	lines := strings.Split(body, "\n")
	idx := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == freezeHeader {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, fmt.Errorf("%s 找不到 1.0 收口台账（表头须逐字为：%s）", maturityName, freezeHeader)
	}
	if idx+1 >= len(lines) || !strings.HasPrefix(strings.TrimSpace(lines[idx+1]), "|---") {
		return nil, fmt.Errorf("%s 收口台账表头之后缺分隔行（|---| 形态）", maturityName)
	}
	var rows []freezeRow
	for i := idx + 2; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "|") {
			break
		}
		cells := splitMaturityRow(line)
		if len(cells) < 6 {
			return nil, fmt.Errorf("%s 收口台账行只有 %d 列（须 6 列：%s），行内容：%s",
				maturityName, len(cells), strings.Trim(freezeHeader, "|"), line)
		}
		rows = append(rows, freezeRow{
			Pkg:      cells[0],
			Disp:     cells[1],
			Evidence: cells[2],
			Target:   cells[3],
			Judge:    cells[4],
			Status:   cells[5],
		})
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("%s 收口台账一行都没有（表头下没有数据行）", maturityName)
	}
	return rows, nil
}

// checkFreezeLedger 判台账与 Experimental 集合、盘点表的三向一致。
func checkFreezeLedger(rows []freezeRow, experimental map[string]bool, inventory []maturityRow) []string {
	probs := []string{}
	invClass := map[string]string{}
	for _, r := range inventory {
		invClass[r.Pkg] = r.Class
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.Pkg] {
			probs = append(probs, fmt.Sprintf("%s：收口台账包 %s 重复登记——同一包两行，收口结论读哪行无从定位", maturityName, r.Pkg))
		}
		seen[r.Pkg] = true
		if !experimental[r.Pkg] {
			probs = append(probs, fmt.Sprintf("%s：收口台账行 %s 不是清单里的 Experimental 包——台账只收 Experimental 的口", maturityName, r.Pkg))
		}
		knownDisp := false
		for _, d := range freezeDispositions {
			if r.Disp == d {
				knownDisp = true
				break
			}
		}
		if !knownDisp {
			probs = append(probs, fmt.Sprintf("%s：包 %s 的 1.0 处置 %q 不在值域（%s）里——处置是收口决定，值域外读不懂",
				maturityName, r.Pkg, r.Disp, strings.Join(freezeDispositions, " / ")))
		}
		if strings.TrimSpace(r.Target) == "" || r.Target == "—" {
			probs = append(probs, fmt.Sprintf("%s：包 %s 的目标版本为空——没有目标的收口无从验收", maturityName, r.Pkg))
		}
		if strings.TrimSpace(r.Judge) == "" || r.Judge == "—" {
			probs = append(probs, fmt.Sprintf("%s：包 %s 的负责判据为空——收口决定没有判据就无从复核", maturityName, r.Pkg))
		}
		if strings.TrimSpace(r.Status) == "" || r.Status == "—" {
			probs = append(probs, fmt.Sprintf("%s：包 %s 的状态为空——open/已收口必须显式", maturityName, r.Pkg))
		}
		if r.Disp == freezePromote {
			if strings.TrimSpace(r.Evidence) == "" || r.Evidence == "—" {
				probs = append(probs, fmt.Sprintf("%s：包 %s 处置=晋级但三维证据格为空——冻结集不收没有三维证据的晋级（缺证据 = 愿望，不是收口）", maturityName, r.Pkg))
			}
			if invClass[r.Pkg] != classPromote {
				probs = append(probs, fmt.Sprintf("%s：包 %s 台账处置=晋级但盘点表分类=%s——两份登记面打架（晋级处置必须以晋级候选分类为前提）", maturityName, r.Pkg, invClass[r.Pkg]))
			}
			continue
		}
		if strings.TrimSpace(r.Evidence) == "" || r.Evidence == "—" {
			probs = append(probs, fmt.Sprintf("%s：包 %s 处置=%s 但理由格为空——明文留也要把「1.0 后升级风险自负」说清楚", maturityName, r.Pkg, r.Disp))
		}
		if r.Disp == freezeRetire && invClass[r.Pkg] != classRetire && invClass[r.Pkg] != classDemote {
			probs = append(probs, fmt.Sprintf("%s：包 %s 台账处置=待废弃但盘点表分类=%s——两份登记面打架", maturityName, r.Pkg, invClass[r.Pkg]))
		}
	}
	for pkg := range experimental {
		if !seen[pkg] {
			probs = append(probs, fmt.Sprintf("%s：清单里的 Experimental 包 %s 没有收口台账行——1.0 冻结集不许有没被收口决定的包（漏一行 = 那个包对 1.0 隐形）",
				maturityName, pkg))
		}
	}
	return probs
}

// checkMaturity 判盘点面与清单 Experimental 集合是否一致。
//
// 读不到盘点面 = 给不出结论（error，退出码 2）——盘点面是晋级判据的执行体，
// 缺了它「晋级候选有没有证据」没人判。
func checkMaturity(root string, m *Manifest) ([]string, error) {
	body, err := os.ReadFile(filepath.Join(root, maturityName))
	if err != nil {
		return nil, fmt.Errorf("读不到成熟度盘点面 %s：%w", maturityName, err)
	}
	rows, updated, err := parseMaturity(string(body))
	if err != nil {
		return nil, err
	}
	var probs []string
	if _, dateErr := time.Parse("2006-01-02", updated); dateErr != nil {
		probs = append(probs, fmt.Sprintf(
			"%s 的 Updated %q 不是 YYYY-MM-DD：盘点面自己的版本戳都不可信", maturityName, updated))
	}

	// 实验集合：清单里全部 Experimental 包。
	experimental := map[string]bool{}
	for _, e := range m.Packages {
		if e.Level == LevelExperimental {
			experimental[e.Pkg] = true
		}
	}

	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.Pkg] {
			probs = append(probs, fmt.Sprintf(
				"%s：包 %s 重复盘点——同一包两行，判到哪行无从定位", maturityName, r.Pkg))
		}
		seen[r.Pkg] = true

		if !experimental[r.Pkg] {
			probs = append(probs, fmt.Sprintf(
				"%s：盘点行 %s 不是清单里的 Experimental 包（晋级成 Stable / 已废弃的包要撤行——行与级别同生命周期）",
				maturityName, r.Pkg))
		}
		if !isKnownClass(r.Class) {
			probs = append(probs, fmt.Sprintf(
				"%s：包 %s 的分类 %q 不在五分类（%s）里——分类是盘点的承诺，值域外的取值读不懂",
				maturityName, r.Pkg, r.Class, strings.Join(maturityClasses, " / ")))
		}
		if strings.TrimSpace(r.Basis) == "" || r.Basis == "—" {
			probs = append(probs, fmt.Sprintf(
				"%s：包 %s 的依据格为空——没有依据的分类无从复核", maturityName, r.Pkg))
		}
		if r.Class == classPromote {
			for _, field := range []struct{ name, val string }{
				{"breaking 窗口", r.Breaking},
				{"宿主接入", r.Adoption},
				{"故障测试", r.Fault},
			} {
				if strings.TrimSpace(field.val) == "" || field.val == "—" {
					probs = append(probs, fmt.Sprintf(
						"%s：包 %s 标了晋级候选但「%s」证据为空——晋级三维（无 breaking 窗口 + 宿主接入 + 故障测试）缺一格就不是晋级，是愿望",
						maturityName, r.Pkg, field.name))
				}
			}
		}
	}
	for pkg := range experimental {
		if !seen[pkg] {
			probs = append(probs, fmt.Sprintf(
				"%s：清单里的 Experimental 包 %s 没有盘点行——「维持演进」不能变成「永远没人盘」（漏盘一个 = 那个包退出了成熟度管理）",
				maturityName, pkg))
		}
	}

	// 1.0 收口台账（issue #630）：与盘点表共用同一份 body。
	freezeRows, err := parseFreezeLedger(string(body))
	if err != nil {
		return nil, err
	}
	probs = append(probs, checkFreezeLedger(freezeRows, experimental, rows)...)
	return probs, nil
}

// isKnownClass 判分类是否在五值域内。
func isKnownClass(c string) bool {
	for _, k := range maturityClasses {
		if c == k {
			return true
		}
	}
	return false
}
