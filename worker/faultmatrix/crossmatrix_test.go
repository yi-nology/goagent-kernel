// crossmatrix_test.go —— 机制交叉矩阵的**登记面与机判**（issue #632）。
//
// faultmatrix 的部署矩阵判「单机制 × 部署模式」；多机制**同时**故障的交叉
// 形态（接管×副作用提交、介入×续期、双介入、接管×SOP 失效）此前零覆盖
// 且无交叉登记。本文件把「机制对 → 用例」收成一张可机判的表：
//
//   - 行 = 机制对（requiredCrossPairs 是**必须登记**的对清单：新机制判据
//     落地时必须评估与既有机制的交叉注入格——未登记的交叉类出现即红）；
//   - 格 = 用例（run）——每对至少一条 TestFault* 进 fault-injection 层，
//     删格即红（缺对）。
//
// 骨架沿用 matrix_selfcheck_test.go 的 checkMatrix 形态：自检纯函数 +
// 反向验证用例（坏声明当天即红，不等执行时才炸）。

package faultmatrix

import (
	"fmt"
	"testing"
)

// crossPair 机制交叉矩阵的一行：机制对 + 交叉用例。
type crossPair struct {
	// id 机制对标识（唯一；必须已登记进 requiredCrossPairs——未登记的
	// 交叉类出现即红，迫使新机制判据先过「与谁交叉」的评估）。
	id string
	// why 这对为什么最贵（登记理由；理由为空的格不许存在）。
	why string
	// run 交叉用例本体（TestFault* 命名函数——同时被 fault-injection 层
	// 独立执行，矩阵这里保证「每对至少一条」的登记完整性）。
	run func(*testing.T)
}

// requiredCrossPairs 必须登记交叉格的机制对清单（#632 起步四组）。
// 新增机制判据时在此扩对 + 补用例：漏对红、未登记对红。
var requiredCrossPairs = []string{
	// 接管 × 副作用提交：旧持有者 commit 与接管方栅栏提交并发（双终态形态）。
	"takeover-vs-late-commit",
	// 介入 × 续期：强释与续期并发（非互斥对——钉「强释必胜、续期不复活」）。
	"intervention-vs-renewal",
	// 介入 × 介入：双介入并发（INVARIANTS multi-replica-race 行点名的缺口）。
	"intervention-vs-intervention",
	// 接管 × SOP 失效传播：换代与旧代判定并发（重跑授权绑定旧版本 fail-closed）。
	"takeover-vs-sop-invalidate",
}

// crossMatrix 交叉矩阵的唯一声明面（执行前自检完整性）。
var crossMatrix = []crossPair{
	{id: "takeover-vs-late-commit", why: "两边都想写终态：栅栏只放一个", run: TestFaultTakeoverVsLateCommitFencedSingleWinner},
	{id: "intervention-vs-renewal", why: "非互斥对的收场一致性最容易被想当然", run: TestFaultInterventionVsRenewal},
	{id: "intervention-vs-intervention", why: "双介入必须收敛为一次有效转换", run: TestFaultDoubleInterventionSingleWinner},
	{id: "takeover-vs-sop-invalidate", why: "换代后旧代判定 fail-closed 的三个方向", run: TestFaultTakeoverVsSOPInvalidateFailClosed},
}

// checkCrossMatrix 交叉矩阵自检（纯函数）：
//   - 每行 id 唯一、非空、已登记进 required、why 非空、run 非 nil；
//   - required 的每一对必须有格（漏格 = 声明了要交叉却没人守）。
func checkCrossMatrix(matrix []crossPair, required []string) error {
	declared := map[string]bool{}
	for _, pair := range matrix {
		switch {
		case pair.id == "":
			return fmt.Errorf("交叉矩阵存在无 id 的行")
		case declared[pair.id]:
			return fmt.Errorf("交叉矩阵机制对重复: %s", pair.id)
		case pair.why == "":
			return fmt.Errorf("交叉格 %s 缺登记理由（这对为什么最贵）", pair.id)
		case pair.run == nil:
			return fmt.Errorf("交叉格 %s 没有用例", pair.id)
		}
		registered := false
		for _, want := range required {
			if want == pair.id {
				registered = true
				break
			}
		}
		if !registered {
			return fmt.Errorf("交叉格 %s 未登记进 requiredCrossPairs——新机制的交叉面必须先过评估再落格", pair.id)
		}
		declared[pair.id] = true
	}
	for _, want := range required {
		if !declared[want] {
			return fmt.Errorf("交叉矩阵缺格：机制对 %s 已登记却无用例", want)
		}
	}
	return nil
}

// TestFaultMechanismCrossMatrix 交叉矩阵门禁：自检红即不执行；通过后逐格
// 跑交叉用例（用例本体是 TestFault*，fault-injection 层会再独立执行一遍——
// 两个入口各守一件事：这里守登记完整性，那边守用例可独立执行）。
func TestFaultMechanismCrossMatrix(t *testing.T) {
	if err := checkCrossMatrix(crossMatrix, requiredCrossPairs); err != nil {
		t.Fatalf("机制交叉矩阵自检失败: %v", err)
	}
	for _, pair := range crossMatrix {
		t.Run(pair.id, pair.run)
	}
}

// TestCrossMatrixSelfCheckRejectsBadShape 反向验证：坏声明必须红——
// 漏格 / 未登记对 / 重复 id / 缺理由 / 缺用例五条路径各打一次。
func TestCrossMatrixSelfCheckRejectsBadShape(t *testing.T) {
	good := []crossPair{
		{id: "a-vs-b", why: "r1", run: func(*testing.T) {}},
		{id: "b-vs-c", why: "r2", run: func(*testing.T) {}},
	}
	required := []string{"a-vs-b", "b-vs-c"}
	if err := checkCrossMatrix(good, required); err != nil {
		t.Fatalf("合法声明不得红: %v", err)
	}

	cases := []struct {
		name     string
		matrix   []crossPair
		required []string
	}{
		{"漏格", good[:1], required},
		{"未登记对", []crossPair{{id: "x-vs-y", why: "r", run: func(*testing.T) {}}}, nil},
		{"重复 id", []crossPair{{id: "a-vs-b", why: "r1", run: func(*testing.T) {}}, {id: "a-vs-b", why: "r2", run: func(*testing.T) {}}}, []string{"a-vs-b"}},
		{"缺理由", []crossPair{{id: "a-vs-b", run: func(*testing.T) {}}}, []string{"a-vs-b"}},
		{"缺用例", []crossPair{{id: "a-vs-b", why: "r1"}}, []string{"a-vs-b"}},
		{"空 id", []crossPair{{id: "", why: "r", run: func(*testing.T) {}}}, []string{"a-vs-b"}},
	}
	for _, tc := range cases {
		if err := checkCrossMatrix(tc.matrix, tc.required); err == nil {
			t.Fatalf("%s：坏声明未被自检打红——登记面没有牙齿", tc.name)
		}
	}
}
