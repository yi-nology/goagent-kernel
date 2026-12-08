// ownershipmatrix_test.go —— 「执行模型 × 所有权判定」验收矩阵（issue #631）。
//
// 四套执行资格机制（进程内租约 / 跨进程交接 / 跨区域权威 / 远程执行体）
// 此前各自只有单点判据，组合场景零验收。本文件把组合收成一张可机判的表：
//
//   - 行 = 执行模型（单模型四行 + 两两交错三行——交错行只登记 issue 点名的
//     三组最贵组合，不追全排列）；
//   - 列 = 所有权语义五项（唯一权威 / 换代 fencing / 迟到提交拒绝 /
//     交接原子性 / 回执送达）；
//   - 格 = 场景函数（可执行）或**书面豁免**（该模型组合下语义确实不适用；
//     「—」不算理由）。
//
// 机判：每行五列齐全（缺列红）、格二选一非空（双空 / 双填红）、语义 id 在
// 登记清单内（未知语义红）；执行阶段逐格真跑（豁免格打印豁免理由）。
// 场景执行体在 ownership_scenarios_test.go（跨包 Test 不可 import，格子一律
// 指向本地场景，用同一批生产判据面组合）。

package faultmatrix

import (
	"fmt"
	"testing"
)

// ownershipSemantics 所有权语义列（值域封闭；新语义先进登记清单）。
type ownershipSemantics string

const (
	semUniqueAuthority    ownershipSemantics = "unique-authority"     // 唯一权威：任一时刻恰好一个持有者
	semGenerationFencing  ownershipSemantics = "generation-fencing"   // 换代 fencing：代次严格递增、旧代必拒
	semLateCommitRejected ownershipSemantics = "late-commit-rejected" // 迟到提交拒绝：败者路径可观测
	semHandoffAtomicity   ownershipSemantics = "handoff-atomicity"    // 交接原子性：在途交接不可被单方面撕掉
	semReceiptDelivery    ownershipSemantics = "receipt-delivery"     // 回执送达：按寻址落地、终态只结算一次
)

// allOwnershipSemantics 语义登记清单（值域单一真相）。
func allOwnershipSemantics() []ownershipSemantics {
	return []ownershipSemantics{
		semUniqueAuthority, semGenerationFencing, semLateCommitRejected,
		semHandoffAtomicity, semReceiptDelivery,
	}
}

// ownershipMatrixCell 一格：场景函数**或**书面豁免（二选一，双空 / 双填都红）。
type ownershipMatrixCell struct {
	scenario func(*testing.T)
	waiver   string
}

// ownershipMatrixRow 一行（执行模型）＋ 五列语义格。
type ownershipMatrixRow struct {
	model string
	cells map[ownershipSemantics]ownershipMatrixCell
}

// ownershipMatrix 矩阵唯一声明面。行序即读序：单模型自上而下，交错行在后。
var ownershipMatrix = []ownershipMatrixRow{
	{
		model: "inproc-lease（进程内租约：taskboard 令牌栅栏）",
		cells: map[ownershipSemantics]ownershipMatrixCell{
			semUniqueAuthority:    {scenario: runConcurrentClaimUniqueness},
			semGenerationFencing:  {scenario: runLongTaskLeaseExpiry},
			semLateCommitRejected: {scenario: runNetworkPartitionLeaseTakeover},
			semHandoffAtomicity:   {waiver: "进程内租约无交接单；领取原子性即 unique-authority 格（同一机制同一用例族）"},
			semReceiptDelivery:    {waiver: "进程内租约无回执寻址语义（回执是交接单的载体）"},
		},
	},
	{
		model: "crossproc-handoff（跨进程交接：handoff Desk 四问契约）",
		cells: map[ownershipSemantics]ownershipMatrixCell{
			semUniqueAuthority:    {scenario: runHandoffUniqueAuthority},
			semGenerationFencing:  {scenario: runHandoffGenerationFencing},
			semLateCommitRejected: {scenario: runHandoffGenerationFencing}, // 迟到回执拒收 = 交接形态的迟到提交拒绝（同一场景两语义）
			semHandoffAtomicity:   {scenario: runHandoffAtomicity},
			semReceiptDelivery:    {scenario: runHandoffReceiptDelivery},
		},
	},
	{
		model: "crossregion-ownership（跨区域权威：ownership Epoch 两阶段 + fence）",
		cells: map[ownershipSemantics]ownershipMatrixCell{
			semUniqueAuthority:    {scenario: runOwnershipUniqueAuthority},
			semGenerationFencing:  {scenario: runOwnershipGenerationFencing},
			semLateCommitRejected: {scenario: runOwnershipLateCommitRejected},
			semHandoffAtomicity:   {waiver: "跨区域权威无交接单；它的原子性语义是「确认 = 一次原子换代」，由 generation-fencing 格覆盖"},
			semReceiptDelivery:    {waiver: "回执是交接单的载体；跨区域权威与交接的交错在 interleave 行覆盖"},
		},
	},
	{
		model: "remote-runner（远程执行体：runner 六步判据 + 栅栏落地）",
		cells: map[ownershipSemantics]ownershipMatrixCell{
			semUniqueAuthority:    {waiver: "执行体选择的唯一性与确定性由 runnertest 选择器契约套件守（调度侧语义），不在所有权语义列"},
			semGenerationFencing:  {scenario: runRunnerGenerationFencing},
			semLateCommitRejected: {scenario: runRunnerGenerationFencing}, // 栅栏落地 = 旧代必拒（同一场景两语义）
			semHandoffAtomicity:   {waiver: "执行权转移判定是纯函数；它与交接单的交错在 interleave 行覆盖"},
			semReceiptDelivery:    {waiver: "同上——runner 行与回执送达的交错在 interleave 行覆盖"},
		},
	},

	// ── 交错行：issue #631 点名的三组最贵组合（不追全排列，逐组留痕）──
	{
		model: "交错：交接中换代（crossproc-handoff × crossregion-ownership）",
		cells: map[ownershipSemantics]ownershipMatrixCell{
			semUniqueAuthority:    {scenario: runHandoffDuringOwnershipTransfer},
			semGenerationFencing:  {scenario: runHandoffDuringOwnershipTransfer}, // 两套代次各自独立、互不越权
			semLateCommitRejected: {scenario: runHandoffDuringOwnershipTransfer}, // 重复回执必拒
			semHandoffAtomicity:   {scenario: runHandoffDuringOwnershipTransfer},
			semReceiptDelivery:    {scenario: runHandoffDuringOwnershipTransfer},
		},
	},
	{
		model: "交错：权威未确认时旧区域租约接管并提交（crossregion-ownership × inproc-lease）",
		cells: map[ownershipSemantics]ownershipMatrixCell{
			semUniqueAuthority:    {scenario: runWorkerTakeoverUnderPendingOwnership},
			semGenerationFencing:  {scenario: runWorkerTakeoverUnderPendingOwnership},
			semLateCommitRejected: {scenario: runWorkerTakeoverUnderPendingOwnership},
			semHandoffAtomicity:   {waiver: "这组交错无交接单参与（worker 接管 × 权威换代）"},
			semReceiptDelivery:    {waiver: "同上"},
		},
	},
	{
		model: "交错：远程执行体转移后 handoff 回执迟到（remote-runner × crossproc-handoff）",
		cells: map[ownershipSemantics]ownershipMatrixCell{
			semUniqueAuthority:    {scenario: runHandoffReceiptAfterRunnerTransfer}, // 执行权唯一 + 寻址绑定不随转移改写
			semGenerationFencing:  {waiver: "栅栏语义已由 remote-runner 行 generation-fencing 格覆盖；交错行加的是寻址与回执维度"},
			semLateCommitRejected: {scenario: runHandoffReceiptAfterRunnerTransfer}, // 迟到回执照常落地 + 重复回执必拒
			semHandoffAtomicity:   {scenario: runHandoffReceiptAfterRunnerTransfer},
			semReceiptDelivery:    {scenario: runHandoffReceiptAfterRunnerTransfer},
		},
	},
}

// checkOwnershipMatrix 矩阵自检（纯函数）：未知语义红、缺列红、格双空 / 双填红。
func checkOwnershipMatrix(rows []ownershipMatrixRow, valid []ownershipSemantics) error {
	known := map[ownershipSemantics]bool{}
	for _, s := range valid {
		known[s] = true
	}
	models := map[string]bool{}
	for _, row := range rows {
		if row.model == "" {
			return fmt.Errorf("矩阵存在无 model 的行")
		}
		if models[row.model] {
			return fmt.Errorf("矩阵行重复: %s", row.model)
		}
		models[row.model] = true
		for _, s := range valid {
			cell, ok := row.cells[s]
			if !ok {
				return fmt.Errorf("行 %s 缺语义列 %s——五列必须齐全", row.model, s)
			}
			if cell.scenario == nil && cell.waiver == "" {
				return fmt.Errorf("行 %s 列 %s 的格是空的——场景或书面豁免二选一", row.model, s)
			}
			if cell.scenario != nil && cell.waiver != "" {
				return fmt.Errorf("行 %s 列 %s 的格场景与豁免双填——二选一", row.model, s)
			}
		}
		for s := range row.cells {
			if !known[s] {
				return fmt.Errorf("行 %s 出现未登记语义 %q——新语义先进登记清单", row.model, s)
			}
		}
	}
	return nil
}

// TestFaultOwnershipExecutionMatrix 执行模型 × 所有权语义矩阵门禁：
// 自检红即不执行；通过后逐格真跑（豁免格打印豁免理由——豁免是显式声明，
// 不是静默跳过）。进 fault-injection 层（TestFault* 命名）。
func TestFaultOwnershipExecutionMatrix(t *testing.T) {
	if err := checkOwnershipMatrix(ownershipMatrix, allOwnershipSemantics()); err != nil {
		t.Fatalf("所有权执行矩阵自检失败: %v", err)
	}
	for _, row := range ownershipMatrix {
		for _, s := range allOwnershipSemantics() {
			cell := row.cells[s]
			if cell.waiver != "" {
				t.Logf("豁免 %s × %s：%s", row.model, s, cell.waiver)
				continue
			}
			t.Run(fmt.Sprintf("%s×%s", row.model, s), cell.scenario)
		}
	}
}

// TestOwnershipMatrixSelfCheckRejectsBadShape 反向验证：坏声明必须红。
func TestOwnershipMatrixSelfCheckRejectsBadShape(t *testing.T) {
	good := func() []ownershipMatrixRow {
		return []ownershipMatrixRow{{
			model: "m",
			cells: map[ownershipSemantics]ownershipMatrixCell{
				semUniqueAuthority:    {scenario: func(*testing.T) {}},
				semGenerationFencing:  {waiver: "w"},
				semLateCommitRejected: {scenario: func(*testing.T) {}},
				semHandoffAtomicity:   {scenario: func(*testing.T) {}},
				semReceiptDelivery:    {scenario: func(*testing.T) {}},
			},
		}}
	}
	if err := checkOwnershipMatrix(good(), allOwnershipSemantics()); err != nil {
		t.Fatalf("合法声明不得红: %v", err)
	}
	cases := []struct {
		name string
		rows func() []ownershipMatrixRow
	}{
		{"缺列", func() []ownershipMatrixRow {
			r := good()
			delete(r[0].cells, semReceiptDelivery)
			return r
		}},
		{"格双空", func() []ownershipMatrixRow {
			r := good()
			r[0].cells[semReceiptDelivery] = ownershipMatrixCell{}
			return r
		}},
		{"格双填", func() []ownershipMatrixRow {
			r := good()
			r[0].cells[semReceiptDelivery] = ownershipMatrixCell{
				scenario: func(*testing.T) {}, waiver: "w",
			}
			return r
		}},
		{"未知语义", func() []ownershipMatrixRow {
			r := good()
			r[0].cells["bogus-semantics"] = ownershipMatrixCell{waiver: "w"}
			return r
		}},
		{"重复行", func() []ownershipMatrixRow { return append(good(), good()...) }},
	}
	for _, tc := range cases {
		if err := checkOwnershipMatrix(tc.rows(), allOwnershipSemantics()); err == nil {
			t.Fatalf("%s：坏声明未被自检打红——矩阵登记面没有牙齿", tc.name)
		}
	}
}
