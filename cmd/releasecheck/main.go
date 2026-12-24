// Command releasecheck —— 发版纪律的机器判据（把散文变成门禁）。
//
// 五条纪律此前只写在 AGENTS.md「发版纪律」与 docs/AI-GUIDE.md §3.6 里，
// 全靠人手工核对。它们各自对应一种**只有下游才会发现**的残缺：
//
//  1. **tag 快照里的 CHANGELOG 必须已含该 tag 自己那一段**。顺序反了（先打 tag
//     后生成）⇒ 下游 go mod download 拿到的模块里，发布说明缺自己那版。
//  2. **CHANGELOG 不得含 U+FFFD**。源 commit message 带坏字节时生成器会忠实
//     复现，而坏字节在两侧都读不出原因。
//  3. **一个提交只装一类内容**。「依赖文件 + 非依赖文件」混装会让行为变更落进
//     「依赖地板」段——下游扫 breaking 时根本看不见（2026-10-25 v0.13.0 实例）。
//  4. **tag 必须是 annotated**。轻量 tag 承载不了发布说明，只剩一个指向。
//  5. **CHANGELOG 的版本段必须覆盖本仓全部 tag**。一次合并就能把历史段整批
//     换成近段（v0.64.2 吞 78 段延续 10 个版本无人发现，issue #495）——
//     本版段判据只看本版，历史段消失时它照样绿。
//
// # 判定面：只在 tag 快照上判
//
// HEAD 没有 exact tag（普通提交 / PR 分支）⇒ **显式跳过并 exit 0**。故它可以
// 安全地挂在 make check 里：日常绿，打 tag 后 CI 的 tag 运行必然有 exact tag，
// 那时它才是硬判据。这条与「跳过必须显式、不许静默」一致——跳过时会打印原因。
//
// # 为什么第 3 条带一张闭合的 legacy 清单
//
// 已发布的提交不可重写（改写公开历史会让下游按 commit 引用的校验失效）。故
// 历史上已发生的混装只能登记、不能修；清单**只减不增**，新增混装一律报红。
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/oagentkit/runtime/procx"
	"github.com/oekit/pkg/errors"
)

// errInconclusive 数据源不可达导致门禁给不出结论（退出码 2，区别于违规退出码 1）。
var errInconclusive = errors.New("releasecheck: 无法取得 GitHub Releases 事实，给不出结论")

const changelogPath = "CHANGELOG.md"

// legacyMixed 已发布历史里已知的混装提交（**闭合清单，只减不增**）。
//
// 判据不变：新提交一旦混装就红。这张表存在只因为「已发布的历史不可重写」——
// 不登记它们，本门禁在 v0.41.0 上会永远红，而红理由是既成事实、修不了。
var legacyMixed = map[string]string{
	"c6ed983": "v0.102.0 窗口：依赖 patch 波主提交（PR #765）的 go.mod/go.sum（guardx v0.34.1 / " +
		"toolgate v0.19.1 / pkg v0.89.1 三地板）与红利收编（stringx.TruncRunes ×2 单源化）、" +
		"archcheck requires 登记、README 校准混装。不可重写：① v0.102.0 tag 已被 " +
		"proxy.golang.org 与 goproxy.cn 双缓存（实测 200，重发即毒化）；② 共享 main 并发推进，" +
		"强推重排会让全部在途分支失效。依赖部分是三 patch 收口的必然载体，与红利收编互为因果" +
		"（收编依赖新 stringx API，不抬地板编译不过）；行为变更已在 CHANGELOG v0.102.0 段写明，未藏进依赖段",
	"ed42fbc": "v0.100.0 窗口：scheduling 消费上游主提交（PR #739）的 go.mod/go.sum（concurrency " +
		"v0.49→0.50 / pkg v0.80.1→0.82.0 地板）与 fair.go/priority.go 薄封装混装。不可重写：" +
		"① 已随 v0.100.0 tag 进入公共代理（goproxy.io 已缓存，重发即毒化）；② main 为共享 main，" +
		"并发会话持续推进，强推重排会让全部在途分支失效。依赖部分是改指上游的地板前提" +
		"（不抬版本编译不过），与薄封装互为因果；行为变更已在 CHANGELOG v0.100.0 段写明，未藏进依赖段",
	"8852311": "v0.100.0 窗口：delta 门面主提交（PR #740）的 go.mod/go.sum（runtime v0.14.3→0.15.0）" +
		"与门面代码/登记面混装。不可重写（同上：tag 已入代理缓存、共享 main 不可强推）。" +
		"依赖部分是门面上抛 runtime v0.15.0 的地板要求，与门面转发互为因果；" +
		"行为变更已在 CHANGELOG v0.100.0 段写明（delta 转门面），未藏进依赖段",
	"d9c8b66": "v0.100.0 窗口：tooldisclose 门面主提交（PR #741）的 go.mod/go.sum（toolgate v0.18.1→0.19.0）" +
		"与门面代码/登记面混装。不可重写（同上）。依赖部分是门面上抛 toolgate v0.19.0 的地板要求，" +
		"与门面转发互为因果；行为变更已在 CHANGELOG v0.100.0 段写明，未藏进依赖段",
	"4a75ad5": "v0.100.0 窗口：backend 门面主提交（PR #744）的 go.mod/go.sum（guardx v0.33.1→0.34.0）" +
		"与门面代码/消费方改指/seam 基线混装。不可重写（同上）。依赖部分是门面上抛 guardx v0.34.0 " +
		"的地板要求，与门面转发互为因果；行为变更已在 CHANGELOG v0.100.0 段写明，未藏进依赖段",
	"42b34df": "v0.100.0 窗口：ptc 删包主提交（PR #746）的 go.mod/go.sum（新增 tools v0.21.0 地板）" +
		"与删包/import 改指/登记面混装。不可重写（同上）。依赖部分是删包后消费方改指 tools/ptc 的" +
		"唯一入口（不加地板编译不过），与删包互为因果；行为变更已在 CHANGELOG v0.100.0 段写明" +
		"（ptc 整包上抛，-9403 行），未藏进依赖段",
	"2f1f788": "v0.99.1：checkpoint.SeqGate 改指上游 oekit/pkg/seqgate 的主提交（PR #729）的 " +
		"go.mod/go.sum（oekit/pkg 地板 v0.78.0→v0.80.0）与门面代码（checkpoint/checkpoint.go " +
		"删本地实现 + checkpoint/seqgate.go 新增薄封装）混装。按门禁指引本应拆成两个提交，但：" +
		"① 其窗口已随 v0.99.1 tag 与 GitHub Release 发布（2026-12-12），tag 不可删改、" +
		"同一号不可重发（重发会使已缓存消费方集体中毒）；② main 被并发会话持续推进，" +
		"在共享 main 上强推重排历史会令全部在途分支失效，代价大于收益。依赖部分是" +
		"门面上提 pkg/seqgate 子包的唯一入口，与门面改指互为因果（不改指就编译不过）；" +
		"行为变更已在 CHANGELOG v0.99.1 段写明（导出符号零变更、判定语义逐字不变、" +
		"下游须 go mod tidy），未藏进依赖段",
	"a14d78c": "v0.98.1：drain 门面主提交（PR #710）的 go.mod/go.sum（concurrency " +
		"v0.45→0.47 / logx / pkg 三地板同抬）与门面代码/登记面混装。原按门禁指引" +
		"拆分重排，但：① 其窗口已随 v0.98.0 tag 进入 sumdb 与三家公共代理（该号" +
		"已烧、改发本版）；② 此后 main 被并发会话持续推进（#715/#718/#719 叠加），" +
		"强推共享 main 实测被 force-with-lease 拦下——改写会让全部在途分支" +
		"（#711/#717）失效，代价大于收益。依赖部分是门面上抛 concurrency v0.47.0 " +
		"的地板要求，与门面转发代码互为因果（不抬版本编译不过）；行为变更已在 " +
		"CHANGELOG v0.98.1 段写明（drain 转 Deprecated 门面），未藏进依赖段",
	"265befc": "v0.80.0：org 归属回迁主提交（PR #521）的 go.mod module 声明改名与" +
		"全仓自身路径重写混装；已随 v0.80.0 发布不可重写。其依赖部分是 module " +
		"路径 github.com/oagentkit/goagent-kernel → github.com/yi-nology/goagent-kernel，" +
		"与 236 处自身引用重写互为因果（不同步改编译不过）；行为变更已在 v0.80.0 " +
		"CHANGELOG 段写明（module path 破窗），未藏进依赖段",
	"ece11ad": "v0.73.0：三包上抛上游提交的 go.mod/go.sum 与删包/import 重指混装；" +
		"PR #486 已合并发布不可重写。其依赖部分是 oagentkit/tools 从依赖图移除" +
		"（rogpeppe/go-internal 随之降 indirect、mvdan.cc/sh/v3 退出），与被删的" +
		"三个包互为因果（不 tidy 删不干净）；行为变更已在本段与 CHANGELOG 写明" +
		"（三包删除 + 改指上游路径 + 必须 go mod tidy），未藏进依赖段",
	"b2e6305": "v0.70.0：go get oagentkit/toolname 的 go.mod/go.sum 与 README 依赖列同步混装；" +
		"main 已推送不可重写。依赖部分是 v0.70.0 改指的唯一依赖入口，与文档同步同提交",
	"6ad6650": "v0.70.0：toolname 改指 oagentkit 的提交混装 go.mod/go.sum 与 import 重指；" +
		"main 已推送不可重写。其依赖部分是新 module oagentkit/toolname 的引入，与" +
		"import 重指互为因果；行为变更已在 v0.70.0 CHANGELOG 写明，未藏进依赖段",
	"de275a2": "v0.69.0：toolname 上移提交的 go.mod/go.sum 与删包/import 重指混装；" +
		"PR #472 已合并发布不可重写。其依赖部分是 oekit/pkg v0.57→v0.58 的地板抬升，" +
		"与被删包的替代 import 互为因果；行为变更已在本段与 CHANGELOG 写明，未藏进依赖段",
	"02a5e39": "v0.67.0：参考实现迁移主提交的 go.mod/go.sum 与删包文件混装；" +
		"PR #470 已合并发布不可重写。其依赖部分是 pgx/modernc 驱动撤除，与被删的" +
		"两个参考实现互为因果（不 tidy 删不干净）；行为变更已在本段与 CHANGELOG" +
		"写明（examples 两目录删除，消费方改指 runtime 仓），未藏进依赖段",
	"00b4d1d": "v0.66.0：pii/subhub 上移提交的 go.mod/go.sum 与删包/import 重指混装；" +
		"PR #464 已合并发布不可重写。其依赖部分是 oekit/pkg v0.52 到 v0.57 的地板抬升，" +
		"与被删包的替代 import 互为因果（不抬版本编译不过）；行为变更已在本段与" +
		"CHANGELOG 写明（pii Stable 退役），未藏进依赖段",
	"7d8d1af": "v0.41.0：chore(deps) 混装了 backend 测试改动；main 已推送不可重写，" +
		"其非依赖部分是纯测试（下游零动作），行为变更没有借此藏进依赖段",
}

func main() {
	checkReleases := flag.Bool("check-releases", false, "核对全部 git tag 是否均已存在对应 GitHub Release（缺一即红，issue #603）")
	flag.Parse()

	var err error
	if *checkReleases {
		err = runCheckReleases(fetchReleases)
	} else {
		err = run()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "releasecheck: %v\n", err)
		if errors.Is(err, errInconclusive) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

// runCheckReleases 核对仓库全部 git tag 是否都已有对应 GitHub Release（issue #603）。
func runCheckReleases(fetch func() (map[string]bool, error)) error {
	tags, err := listTags()
	if err != nil {
		return err
	}
	rels, err := fetch()
	if err != nil {
		return errors.Wrap(errInconclusive, err.Error())
	}
	missing := missingReleases(tags, rels, "")
	if len(missing) > 0 {
		fmt.Printf("releasecheck: %d 个 git tag 缺失对应的 GitHub Release：\n", len(missing))
		for _, t := range missing {
			fmt.Println("  - " + t)
		}
		fmt.Println("修法：用 `gh release create <tag> --notes ...` 补发缺失公告（详见 issue #603）")
		return fmt.Errorf("发版纪律未满足（tag ↔ GitHub Release 缺口）")
	}
	fmt.Printf("releasecheck: tag ↔ GitHub Release 对账 ✓（全部 %d 个 tag 均有 Release）\n", len(tags))
	return nil
}

func listTags() ([]string, error) {
	rawTags, err := gitOut("tag", "--list")
	if err != nil {
		return nil, err
	}
	var tags []string
	for _, t := range strings.Split(rawTags, "\n") {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}
	return tags, nil
}

func run() error {
	version, ok, err := exactTag()
	if err != nil {
		return err
	}
	if !ok {
		fmt.Println("releasecheck: HEAD 无 exact tag（非发版提交）⇒ 跳过——本门禁只判 tag 快照")
		return nil
	}

	data, err := os.ReadFile(changelogPath)
	if err != nil {
		return fmt.Errorf("读 %s 失败: %w", changelogPath, err)
	}
	md := string(data)

	var problems []string

	// 4. annotated tag
	kind, err := gitOut("cat-file", "-t", version)
	if err != nil {
		return err
	}
	if kind != "tag" {
		problems = append(problems, fmt.Sprintf(
			"tag %s 是 %s（轻量 tag）——轻量 tag 承载不了发布说明，且 go get 的人未必看 tag 注解；用 git tag -a 重打", version, kind))
	}

	// 1. CHANGELOG 含本版段
	if !hasSection(md, version) {
		problems = append(problems, fmt.Sprintf(
			"%s 缺本版段「## [%s]」——tag 快照就是下游拿到的模块内容，先打 tag 后生成会让那一版的发布说明残缺",
			changelogPath, version))
	}

	// 2. 编码损坏
	if line, bad := firstReplacementChar(md); bad {
		problems = append(problems, fmt.Sprintf(
			"%s 第 %d 行含 U+FFFD（替换字符）——源 commit message 里的坏字节被生成器忠实复现了，呈现层修一次并记下来源",
			changelogPath, line))
	}

	// 3. 区间内混装提交
	prev, hasPrev, err := previousTag(version)
	if err != nil {
		return err
	}
	if hasPrev {
		raw, err := gitOut("log", "--format=%x01%H", "--name-only", prev+".."+version)
		if err != nil {
			return err
		}
		for _, v := range mixViolations(parseLog(raw), legacyMixed) {
			problems = append(problems, v.String())
		}
	} else {
		fmt.Printf("releasecheck: 找不到 %s 的前一个 tag ⇒ 跳过混装提交判定（首版场景）\n", version)
	}

	// 5. CHANGELOG 段覆盖全部 tag（历史段整批消失 = 下游读不到旧版发布说明）
	tags, err := listTags()
	if err != nil {
		return err
	}
	for _, t := range missingSections(tags, md) {
		problems = append(problems, fmt.Sprintf(
			"%s 缺历史段「## [%s]」——CHANGELOG 必须覆盖本仓全部 tag（%d 个 tag 只剩少数段的事故见 issue #495）；跑 gen_changelogs.py 全量重生成",
			changelogPath, t, len(tags)))
	}

	// 6. 可选（CI tag 推送开启 RELEASECHECK_VERIFY_RELEASES=1）：此前所有历史 tag 必须已发 GitHub Release。
	if os.Getenv("RELEASECHECK_VERIFY_RELEASES") == "1" {
		rels, rerr := fetchReleases()
		if rerr != nil {
			return errors.Wrap(errInconclusive, rerr.Error())
		}
		for _, t := range missingReleases(tags, rels, version) {
			problems = append(problems, fmt.Sprintf(
				"历史 tag %s 缺少对应的 GitHub Release——发版仪式在 tag 之后中断（issue #603）；请补发 gh release create %s",
				t, t))
		}
	}

	if len(problems) > 0 {
		fmt.Printf("releasecheck: %s 违反发版纪律 %d 处：\n", version, len(problems))
		for _, p := range problems {
			fmt.Println("  - " + p)
		}
		fmt.Println("口径与处置见 docs/AI-GUIDE.md §3.6「任务 F：发版」")
		return fmt.Errorf("发版纪律未满足")
	}

	fmt.Printf("releasecheck: %s 发版纪律 ✓（annotated tag / CHANGELOG 含本版段 / 无编码损坏 / 区间内无混装提交 / 段覆盖全部 %d 个 tag）\n", version, len(tags))
	return nil
}

// exactTag 返回 HEAD 上的 exact tag；没有则 ok=false（不是错误）。
func exactTag() (string, bool, error) {
	out, err := gitOut("describe", "--exact-match", "--tags", "HEAD")
	if err != nil {
		// describe 在没有 exact match 时以非零退出——这是「不是发版提交」，
		// 不是故障。用 stderr 区分真故障与「没匹配上」成本高，故只按
		// 「输出为空=没有 tag」判：有输出却报错才是真故障。
		if out == "" {
			return "", false, nil
		}
		return "", false, err
	}
	return out, true, nil
}

// previousTag 返回给定 tag 之前最近的一个 tag（按 semver 排序不参与——用
// git 的默认可达序，与生成器切段口径一致）。
func previousTag(version string) (string, bool, error) {
	out, err := gitOut("describe", "--tags", "--abbrev=0", version+"^")
	if err != nil {
		if out == "" {
			return "", false, nil
		}
		return "", false, err
	}
	return out, true, nil
}

// gitOut 跑一条 git 命令并返回 trim 过的 stdout（失败时也返回 stdout，
// 供调用方区分「没匹配上」与「真故障」）。
func gitOut(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	// 子进程环境走唯一事实源 procx.ChildEnv，**不继承全量 environ**：本工具在
	// CI 里跑，父进程环境可能带凭据；git 的本地子命令也用不到它们。附带收益是
	// 它默认补 GIT_TERMINAL_PROMPT=0 —— 万一将来有人加了会问凭据的子命令，
	// 也是当场失败而不是把流水线挂死。
	cmd.Env = procx.ChildEnv(nil)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return strings.TrimSpace(string(out)), fmt.Errorf("git %s 失败: %v: %s",
			strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}
