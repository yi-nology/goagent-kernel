// Package delegatetest 委派执行契约的**共享契约测试套件**。
//
// 生命周期: Experimental（v0.81.0 定级）——场景只增不删（additive），
// 契约面稳定前不承诺兼容；分级规则见 docs/api-compat.md。
//
// # 它回答什么
//
// 外部执行体（Coding Harness 一类）的委派执行有三件事无法靠「看起来对」保证：
//
//  1. **身份与围栏同源**：陈旧 Attempt 的提交必须被拒，且零写入；
//  2. **终态只写一次**：取消与完成竞争恰好一个赢家；
//  3. **未知态只走对账**：Certainty=Uncertain 时不得落终态、不得换代重试。
//
// 宿主用 taskboard / commitgate / sideeffect 装配 `delegate.Sink` 时，实现
// 很容易漏掉其中一条（漏掉的形态都是「偶尔放过一次」，单测绿灯）。本套件
// 把这三条固化成**一组可复跑的子测试**：违反哪条契约就红在哪一条。
//
// # 两个判定面
//
//   - `RunSink`：宿主实现的终态接纳面（`delegate.Sink`）——身份 / 封口 /
//     未知态 / 取消竞争；
//   - `RunHarness`：宿主适配的外部执行体面（`Harness`）——能力声明、续跑门、
//     查询稳定性、用量不造假。
//
// # 硬失败不静默跳过
//
// 套件入口一律硬失败，不 `t.Skip`。显式接入套件＝声明「我这个实现要满足
// 契约」——跳过等于把「我没测过」伪装成「我通过了」。
//
// # 两类 Fake Harness
//
// `NewResumableHarness` / `NewNonResumableHarness` 是**测试替身**，不是
// 生产实现：它们按脚本返回结果，用来在宿主的测试里演练 15 个场景
// （正常完成 / 部分完成 / 失败 / 超时 / 取消竞争 / 拒绝 / 能力缺失 /
// 续跑不支持 / 重复事件 / 接管 / 陈旧结果 / 未知态 / 对账命中 / 对账未命中 /
// 无用量回报）。`FakeSink` 同理——它只证明契约可满足，**不提供跨进程原子性**，
// 不得当生产存储（与 sidetest 的分工同一条纪律）。
package delegatetest

import (
	"context"
	"testing"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// SinkFactory 构造被测的终态接纳面。每个子测试调用一次，构造一份全新实现。
type SinkFactory func(t *testing.T) delegate.Sink

// HarnessFactory 构造被测的外部执行体适配面。每个子测试调用一次。
//
// 契约：返回的 Harness 必须在标准请求（`standardRequest`）上产出一个
// **终局 + 完整 + 已知**的结果——套件的通用不变量需要至少一个终态样本。
// 产生哪个终态由 factory 决定（Completed / Failed / Timeout 都可以）。
type HarnessFactory func(t *testing.T) Harness

// Harness 外部执行体的**最小执行契约**（宿主实现，套件提供 Fake）。
//
// 它只定语义，不定传输：stdio / HTTP / 轮询 / 流式都不在接口内。
// 执行体不认识内核的协调机制；身份铸造与终态接纳由 `delegate.Sink` 负责。
type Harness interface {
	// Capabilities 能力声明（Resume 必须显式）。
	Capabilities() delegate.Capabilities
	// Submit 提交一次执行，返回本次尝试的身份。
	Submit(ctx context.Context, req delegate.ExecutionRequest) (delegate.ExecutionRef, error)
	// Query 查询当前状态 / 结果。
	Query(ctx context.Context, ref delegate.ExecutionRef) (delegate.Result, error)
	// Cancel 请求取消。
	Cancel(ctx context.Context, ref delegate.ExecutionRef) error
	// Reconcile 对账外部真实状态；未命中返回 Certainty=Uncertain 的结果。
	Reconcile(ctx context.Context, ref delegate.ExecutionRef) (delegate.Result, error)
}

// RunSink 跑终态接纳面的全部契约场景。
func RunSink(t *testing.T, factory SinkFactory) {
	t.Helper()
	run := func(name string, check func(delegate.Sink) error) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			t.Helper()
			if err := check(factory(t)); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		})
	}
	run("begin_mints_attempt", checkBeginMintsAttempt)
	run("begin_after_terminal_rejected", checkBeginAfterTerminal)
	run("stale_attempt_rejected", checkStaleAttempt)
	run("terminal_sealed_once", checkTerminalSealed)
	run("partial_requires_missing", checkPartialRequiresMissing)
	run("uncertain_blocks_terminal", checkUncertainBlocksTerminal)
	run("retry_before_reconcile_rejected", checkRetryBeforeReconcile)
	run("reconcile_hit_writes_once", checkReconcileHit)
	run("reconcile_miss_stays_uncertain", checkReconcileMiss)
	run("cancel_vs_complete_single_winner", checkCancelVsComplete)
	run("rejected_and_unsupported_distinct", checkRejectedUnsupportedDistinct)
	run("unknown_execution_not_found", checkNotFound)
	run("no_fake_usage", checkNoFakeUsage)
}

// RunHarness 跑外部执行体适配面的通用契约场景。
func RunHarness(t *testing.T, factory HarnessFactory) {
	t.Helper()
	run := func(name string, check func(Harness) error) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			t.Helper()
			if err := check(factory(t)); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		})
	}
	run("capabilities_explicit_resume", checkCapabilities)
	run("submit_mints_valid_ref", checkSubmitMintsRef)
	run("resume_gate", checkResumeGate)
	run("query_result_valid", checkQueryValid)
	run("duplicate_query_stable", checkDuplicateQueryStable)
	run("cancel_after_terminal_stable", checkCancelAfterTerminal)
	run("reconcile_result_valid", checkReconcileResultValid)
	run("no_fake_usage", checkHarnessUsageNotFaked)
}

// standardRequest 套件使用的标准提交请求。
func standardRequest() delegate.ExecutionRequest {
	return delegate.ExecutionRequest{
		ExecutionID: "exec-contract",
		Goal:        "执行一次契约场景",
	}
}
