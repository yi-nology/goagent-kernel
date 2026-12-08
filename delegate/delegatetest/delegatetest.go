// Package delegatetest delegate 的**共享契约测试套件**（Executor + 终态接纳 Sink）。
//
// 生命周期: Experimental（v0.81.0 定级）——本包仍会改、删、拆，不承诺任何
// 兼容，升级风险自负；定级理由见 api-lifecycle.yaml，分级规则见
// docs/api-compat.md。
//
// 宿主（goagent-runtime / 其他执行装配方）把自己的外部 Harness 适配器接进来跑：
// 违反哪条契约就红在哪一条，免得「各写一遍必然各判一套，漂移到没人发现为止」
// （与 sidetest / boardtest / invocationtest 同一范式）。
//
// # 两个判定面
//
//   - `Run`：外部执行体（delegate.Executor）——能力声明、回执与结果三轴、
//     能力缺失时零执行；
//   - `RunSink`：终态接纳面（delegate.Sink）——陈旧 / 封口 / 未知态 /
//     对账命中与未命中，以及取消与完成竞争的恰好一个终态。
//
// ADR-0012 的 15 个场景由 `TestScenarioMatrix` 逐行钉住。
//
// # 只判行为契约，不判传输
//
// 怎么起进程、怎么握手、怎么读 stdout、怎么解析供应商输出，全部归适配器。
// 套件只关心三件事：能力声明是否诚实、回执与结果三轴是否自洽、
// 能力缺失时是否**零执行**。
//
// # 硬失败，不静默跳过
//
// 显式接入套件 = 声明要满足契约。跳过等于把「没测过」伪装成「通过了」。
// Factory 返回的 Fixture 缺 Executor 或缺 Ran 观测面，套件当场红——
// 没有观测面的「零执行」无法验证，接受它就是放行一条空断言。
// # 接入契约（统一判据，issue #635）
//
//   - **入口清单**：`Run`（Executor 矩阵）+ `RunSink`（终态接纳）——两入口
//     **都接**才算接入（只跑 Run 不跑 RunSink 时本仓无信号）；测试替身用
//     `NewFakeSink`。
//
//   - **硬失败口径**：入口一律 `t.Fatalf`，不 `t.Skip`。
//
//   - **最小适配样板**：
//
//     func fixture(s delegatetest.Scenario) delegatetest.Fixture { return myExec(s) }
//     func sink(t *testing.T) delegate.Sink { return mySink() }
//     func TestDelegateContract(t *testing.T) { delegatetest.Run(t, fixture); delegatetest.RunSink(t, sink) }
package delegatetest

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// 参考执行体使用的宿主能力词表（delegate.Capability 是宿主自定词表，
// 这里给套件与参考实现一份最小的共同口径）。
const (
	// CapStructuredOutput 结构化输出能力：正常完成与拒绝场景都需要。
	CapStructuredOutput delegate.Capability = "structured_output"
	// CapSessionResume 续跑能力：声明可续跑的执行体必须提供它。
	CapSessionResume delegate.Capability = "session_resume"
)

// capAbsent 套件用来验证「能力缺失必须零执行」的能力：参考执行体永远不提供。
const capAbsent delegate.Capability = "delegatetest:capability-not-provided"

// Scenario 套件点名的行为脚本。宿主按场景造执行体。
type Scenario string

const (
	// ScenarioCompleted 正常完成：回执 completed、结果 completed/full/known。
	ScenarioCompleted Scenario = "completed"
	// ScenarioRefused 执行方拒绝：回执 refused、结果 rejected（不是 failed）。
	ScenarioRefused Scenario = "refused"
	// ScenarioFailed 执行方尝试后失败：回执 failed、结果 failed（带原因）。
	ScenarioFailed Scenario = "failed"
	// ScenarioUnsupported 能力缺失：执行体不提供请求所需能力。
	ScenarioUnsupported Scenario = "unsupported"
	// ScenarioPartial 部分完成：结果 completed/partial/known，缺失面非空。
	ScenarioPartial Scenario = "partial"
	// ScenarioTimeout 超时且有部分产出：结果 timeout/partial/known，
	// 缺失面与原因必填。
	ScenarioTimeout Scenario = "timeout"
	// ScenarioNoUsage 正常完成但外部未回报用量：UsageReporting=false。
	ScenarioNoUsage Scenario = "no_usage"
)

// Fixture 一个可被套件驱动的执行体 + 可观测事实。
type Fixture struct {
	// Executor 被测执行体。
	Executor delegate.Executor
	// Ran 报告执行体是否被真正驱动过；nil 视为不可观测（套件判红）。
	Ran func() bool
}

// Factory 按场景造一个 Fixture。
type Factory func(scenario Scenario) Fixture

// Run 跑完整套件。宿主把自己的 Factory 传进来即可。
func Run(t *testing.T, factory Factory) {
	t.Helper()
	if factory == nil {
		t.Fatal("Factory 为 nil——接入套件必须提供按场景造执行体的工厂")
	}
	t.Run("normal_completion", func(t *testing.T) {
		if err := checkNormalCompletion(factory(ScenarioCompleted)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("refusal_is_not_failure", func(t *testing.T) {
		if err := checkRefusalIsNotFailure(factory(ScenarioRefused)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("failed_result", func(t *testing.T) {
		if err := checkFailedResult(factory(ScenarioFailed)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("unsupported_never_runs", func(t *testing.T) {
		if err := checkUnsupportedNeverRuns(factory(ScenarioUnsupported)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("resume_declaration", func(t *testing.T) {
		if err := checkResumeDeclaration(factory(ScenarioCompleted)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("partial_completion", func(t *testing.T) {
		if err := checkPartialCompletion(factory(ScenarioPartial)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("timeout_result", func(t *testing.T) {
		if err := checkTimeoutResult(factory(ScenarioTimeout)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("usage_not_faked", func(t *testing.T) {
		if err := checkUsageNotFaked(factory(ScenarioNoUsage)); err != nil {
			t.Fatal(err)
		}
	})
}

func checkNormalCompletion(fx Fixture) error {
	if err := validateFixture(fx); err != nil {
		return err
	}
	req := normalRequest()
	if err := fx.Executor.Offer().Accept(req); err != nil {
		return errors.Wrap(err, "正常完成场景的能力声明必须接受请求")
	}
	receipt, result, err := fx.Executor.Start(context.Background(), validRef(), req)
	if err != nil {
		return errors.Wrap(err, "正常完成不应返回 error（error 只用于产不出回执的故障）")
	}
	if err := receipt.Validate(); err != nil {
		return errors.Wrap(err, "回执不自洽")
	}
	if receipt.Status != delegate.StatusCompleted {
		return fmt.Errorf("回执状态是 %q，期望 %q", string(receipt.Status), string(delegate.StatusCompleted))
	}
	if err := result.Validate(); err != nil {
		return errors.Wrap(err, "结果三轴不自洽")
	}
	if result.Lifecycle != delegate.LifecycleCompleted ||
		result.Completeness != delegate.CompletenessFull ||
		result.Certainty != delegate.CertaintyKnown {
		return fmt.Errorf("正常完成的结果应为 completed/full/known，得到 %s/%s/%s",
			string(result.Lifecycle), string(result.Completeness), string(result.Certainty))
	}
	if !fx.Ran() {
		return errors.New("执行体没有被真正驱动过——正常完成场景必须真的跑一次")
	}
	return nil
}

func checkRefusalIsNotFailure(fx Fixture) error {
	if err := validateFixture(fx); err != nil {
		return err
	}
	receipt, result, err := fx.Executor.Start(context.Background(), validRef(), normalRequest())
	if err != nil {
		return errors.Wrap(err, "拒绝执行是合法回执，不应返回 error")
	}
	if err := receipt.Validate(); err != nil {
		return errors.Wrap(err, "拒绝回执不自洽")
	}
	if receipt.Status != delegate.StatusRefused {
		return fmt.Errorf("回执状态是 %q，期望 %q——拒绝不得混进失败", string(receipt.Status), string(delegate.StatusRefused))
	}
	if err := result.Validate(); err != nil {
		return errors.Wrap(err, "拒绝结果不自洽")
	}
	if result.Lifecycle != delegate.LifecycleRejected {
		return fmt.Errorf("拒绝的生命周期是 %q，期望 %q——拒绝与失败必须分得开",
			string(result.Lifecycle), string(delegate.LifecycleRejected))
	}
	return nil
}

// checkFailedResult 失败必须落在 failed 生命周期并带原因（与拒绝分开）。
func checkFailedResult(fx Fixture) error {
	if err := validateFixture(fx); err != nil {
		return err
	}
	receipt, result, err := fx.Executor.Start(context.Background(), validRef(), normalRequest())
	if err != nil {
		return errors.Wrap(err, "失败是合法回执，不应返回 error")
	}
	if err := receipt.Validate(); err != nil {
		return errors.Wrap(err, "失败回执不自洽")
	}
	if receipt.Status != delegate.StatusFailed {
		return fmt.Errorf("回执状态是 %q，期望 %q", string(receipt.Status), string(delegate.StatusFailed))
	}
	if err := result.Validate(); err != nil {
		return errors.Wrap(err, "失败结果三轴不自洽")
	}
	if result.Lifecycle != delegate.LifecycleFailed {
		return fmt.Errorf("失败的生命周期是 %q，期望 failed", string(result.Lifecycle))
	}
	if strings.TrimSpace(result.Reason) == "" {
		return errors.New("失败结果没有原因——无法决定重试还是改需求")
	}
	if !fx.Ran() {
		return errors.New("失败场景执行体没有被驱动")
	}
	return nil
}

func checkUnsupportedNeverRuns(fx Fixture) error {
	if err := validateFixture(fx); err != nil {
		return err
	}
	req := delegate.Request{Goal: "需要一项执行体没有声明的能力", Needs: []delegate.Capability{capAbsent}}
	_, _, err := fx.Executor.Start(context.Background(), validRef(), req)
	if !errors.Is(err, delegate.ErrUnsupported) {
		return fmt.Errorf("能力缺失必须返回 ErrUnsupported，得到 %v", err)
	}
	if fx.Ran() {
		return errors.New("能力判定失败后执行体仍被驱动——拒绝必须发生在零执行之前")
	}
	return nil
}

func checkResumeDeclaration(fx Fixture) error {
	if err := validateFixture(fx); err != nil {
		return err
	}
	policy := fx.Executor.ResumePolicy()
	if !policy.Valid() {
		return fmt.Errorf("续跑策略 %q 不在词表内", string(policy))
	}
	if err := policy.CheckResume(); policy == delegate.ResumeUnsupported &&
		!errors.Is(err, delegate.ErrResumeUnsupported) {
		return fmt.Errorf("不支持续跑时必须返回 ErrResumeUnsupported，得到 %v", err)
	}
	hasResume := provides(fx.Executor.Offer(), CapSessionResume)
	switch policy {
	case delegate.ResumeUnsupported:
		if hasResume {
			return errors.New("声明不支持续跑，却提供了 session_resume 能力——声明面自相矛盾")
		}
	default:
		if !hasResume {
			return fmt.Errorf("声明续跑策略 %q，却没有提供 session_resume 能力——声明面自相矛盾", string(policy))
		}
	}
	return nil
}

// checkPartialCompletion 部分完成必须带缺失面，且不得被当成完整成功。
func checkPartialCompletion(fx Fixture) error {
	if err := validateFixture(fx); err != nil {
		return err
	}
	receipt, result, err := fx.Executor.Start(context.Background(), validRef(), normalRequest())
	if err != nil {
		return errors.Wrap(err, "部分完成是合法回执，不应返回 error")
	}
	if err := receipt.Validate(); err != nil {
		return errors.Wrap(err, "部分完成的回执不自洽")
	}
	if err := result.Validate(); err != nil {
		return errors.Wrap(err, "部分完成的结果三轴不自洽")
	}
	if result.Lifecycle != delegate.LifecycleCompleted || result.Completeness != delegate.CompletenessPartial {
		return fmt.Errorf("部分完成应为 completed/partial，得到 %s/%s",
			string(result.Lifecycle), string(result.Completeness))
	}
	if !hasNonEmpty(result.Missing) {
		return errors.New("部分完成没有缺失面——说不出缺什么就不能算部分完成")
	}
	if !fx.Ran() {
		return errors.New("部分完成场景执行体没有被驱动")
	}
	return nil
}

// checkTimeoutResult 超时必须落在 timeout 生命周期，且带原因；
// 超时前已产出部分结果时必须能表达 partial + 缺失面。
func checkTimeoutResult(fx Fixture) error {
	if err := validateFixture(fx); err != nil {
		return err
	}
	_, result, err := fx.Executor.Start(context.Background(), validRef(), normalRequest())
	if err != nil {
		return errors.Wrap(err, "超时是可表达的结果，不应返回 error")
	}
	if err := result.Validate(); err != nil {
		return errors.Wrap(err, "超时结果三轴不自洽")
	}
	if result.Lifecycle != delegate.LifecycleTimeout {
		return fmt.Errorf("超时的生命周期是 %q，期望 timeout", string(result.Lifecycle))
	}
	if result.Certainty != delegate.CertaintyKnown {
		return fmt.Errorf("超时的可知性是 %q，期望 known（超时是本地已判定的结论）", string(result.Certainty))
	}
	if result.Completeness != delegate.CompletenessPartial || !hasNonEmpty(result.Missing) {
		return fmt.Errorf("超时前已产出部分结果时必须报 partial + 缺失面，实得 %s / %v",
			string(result.Completeness), result.Missing)
	}
	if !fx.Ran() {
		return errors.New("超时场景执行体没有被驱动")
	}
	return nil
}

// checkUsageNotFaked 外部未回报用量时 UsageReporting 必须为 false，
// 不得补零、不得标成「可计」。
func checkUsageNotFaked(fx Fixture) error {
	if err := validateFixture(fx); err != nil {
		return err
	}
	_, result, err := fx.Executor.Start(context.Background(), validRef(), normalRequest())
	if err != nil {
		return errors.Wrap(err, "无用量回报是合法结果，不应返回 error")
	}
	if err := result.Validate(); err != nil {
		return errors.Wrap(err, "无用量结果三轴不自洽")
	}
	if result.UsageReporting {
		return errors.New("外部未回报用量，UsageReporting 却被标成 true（伪造可计用量）")
	}
	if !fx.Ran() {
		return errors.New("无用量场景执行体没有被驱动")
	}
	return nil
}

// hasNonEmpty 缺失面里是否至少有一项非空。
func hasNonEmpty(items []string) bool {
	for _, item := range items {
		if strings.TrimSpace(item) != "" {
			return true
		}
	}
	return false
}

func validateFixture(fx Fixture) error {
	if fx.Executor == nil {
		return errors.New("Factory 返回的 Fixture 没有 Executor")
	}
	if fx.Ran == nil {
		return errors.New("Fixture 没有 Ran 观测面——「能力缺失必须零执行」无法验证")
	}
	return nil
}

func normalRequest() delegate.Request {
	return delegate.Request{
		Goal:  "对一次变更输出结构化审查结果",
		Needs: []delegate.Capability{CapStructuredOutput},
	}
}

func validRef() delegate.ExecutionRef {
	return delegate.ExecutionRef{Execution: "exec-1", Attempt: 1, Token: "token-1"}
}

func provides(offer delegate.Offer, need delegate.Capability) bool {
	req := delegate.Request{Goal: "capability probe", Needs: []delegate.Capability{need}}
	return offer.Accept(req) == nil
}
