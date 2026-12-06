package delegatetest

import (
	"context"
	"fmt"
	"reflect"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/delegate"
)

// checkCapabilities 能力声明必须自洽（Resume 显式）。
func checkCapabilities(h Harness) error {
	if err := h.Capabilities().Validate(); err != nil {
		return fmt.Errorf("能力声明不自洽: %w", err)
	}
	return nil
}

// checkSubmitMintsRef 提交必须铸出一个自洽的身份，且 ExecutionID 原样保留。
func checkSubmitMintsRef(h Harness) error {
	req := standardRequest()
	ref, err := h.Submit(context.Background(), req)
	if err != nil {
		return fmt.Errorf("提交失败: %w", err)
	}
	if err := ref.Validate(); err != nil {
		return fmt.Errorf("提交返回的身份不自洽: %w", err)
	}
	if ref.ExecutionID != req.ExecutionID {
		return fmt.Errorf("ExecutionID 被改写：%q → %q", req.ExecutionID, ref.ExecutionID)
	}
	return nil
}

// checkResumeGate 续跑门：Supported 才允许 Resume 提交；Unsupported 必须
// 显式拒绝且不铸新 Attempt（禁止用重跑冒充续跑）。
func checkResumeGate(h Harness) error {
	req := standardRequest()
	req.Resume = true
	ref, err := h.Submit(context.Background(), req)
	if h.Capabilities().Resume.Allows() {
		if err != nil {
			return fmt.Errorf("声明支持续跑却在续跑提交时报错: %w", err)
		}
		return ref.Validate()
	}
	if !errors.Is(err, delegate.ErrResumeUnsupported) {
		return fmt.Errorf("声明不支持续跑时，续跑提交必须报 ErrResumeUnsupported，实得 %v", err)
	}
	if ref.AttemptID != 0 || ref.ExecutionID != "" {
		return fmt.Errorf("被拒绝的续跑仍铸出了身份（%+v）——这就是新开 Attempt 冒充续跑", ref)
	}
	return nil
}

// checkQueryValid 查询结果必须自洽。
func checkQueryValid(h Harness) error {
	ref, err := h.Submit(context.Background(), standardRequest())
	if err != nil {
		return err
	}
	res, err := h.Query(context.Background(), ref)
	if err != nil {
		return fmt.Errorf("查询失败: %w", err)
	}
	if err := res.Validate(); err != nil {
		return fmt.Errorf("查询返回的结果不自洽: %w", err)
	}
	return nil
}

// checkDuplicateQueryStable 重复查询终态结果不得改变它（重复事件由游标
// 吸收，状态不得二次迁移）。
func checkDuplicateQueryStable(h Harness) error {
	ctx := context.Background()
	ref, err := h.Submit(ctx, standardRequest())
	if err != nil {
		return err
	}
	first, err := h.Query(ctx, ref)
	if err != nil {
		return err
	}
	second, err := h.Query(ctx, ref)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(first, second) {
		return fmt.Errorf("重复查询改变了结果：%+v → %+v", first, second)
	}
	return nil
}

// checkCancelAfterTerminal 终态后的取消不得改写终态（恰好一个终态）。
func checkCancelAfterTerminal(h Harness) error {
	ctx := context.Background()
	ref, err := h.Submit(ctx, standardRequest())
	if err != nil {
		return err
	}
	before, err := h.Query(ctx, ref)
	if err != nil {
		return err
	}
	// 取消可能返回 nil（幂等收手）或错误（已封口）；两者都合法，
	// 不变量只有一个：终态一字不动。
	_ = h.Cancel(ctx, ref)
	after, err := h.Query(ctx, ref)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before, after) {
		return fmt.Errorf("终态后的取消改写了终态：%+v → %+v", before, after)
	}
	return nil
}

// checkReconcileResultValid 对账结果必须自洽：命中是终态，未命中保持未知。
func checkReconcileResultValid(h Harness) error {
	ctx := context.Background()
	ref, err := h.Submit(ctx, standardRequest())
	if err != nil {
		return err
	}
	res, err := h.Reconcile(ctx, ref)
	if err != nil {
		return fmt.Errorf("对账失败: %w", err)
	}
	if err := res.Validate(); err != nil {
		return fmt.Errorf("对账返回的结果不自洽: %w", err)
	}
	if !res.RequiresReconcile() {
		if _, err := res.Project(); err != nil {
			return fmt.Errorf("对账命中却不是可投影的终态: %w", err)
		}
	}
	return nil
}

// checkHarnessUsageNotFaked 声明 UsageReporting=false 的执行体不得在结果里
// 带一个补零的 Usage。
func checkHarnessUsageNotFaked(h Harness) error {
	if h.Capabilities().UsageReporting {
		return nil // 声明会回报用量 ⇒ 本判据不适用（不是跳过，是条件不成立）。
	}
	ctx := context.Background()
	ref, err := h.Submit(ctx, standardRequest())
	if err != nil {
		return err
	}
	res, err := h.Query(ctx, ref)
	if err != nil {
		return err
	}
	if res.Usage != nil {
		return errors.New("声明不回报用量的执行体却带回了 Usage（补零/造假）")
	}
	return nil
}
