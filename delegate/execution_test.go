package delegate

import (
	"strings"
	"testing"

	"github.com/oekit/pkg/errors"
)

func TestExecutionRefValidate(t *testing.T) {
	valid := ExecutionRef{Execution: "e-1", Attempt: 1, Token: "tok-1"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("合法身份被拒：%v", err)
	}

	cases := []struct {
		name string
		ref  ExecutionRef
		want string
	}{
		{"缺 ExecutionID", ExecutionRef{Attempt: 1, Token: "t"}, "ExecutionID"},
		{"AttemptID 为零", ExecutionRef{Execution: "e", Token: "t"}, "AttemptID"},
		{"缺令牌", ExecutionRef{Execution: "e", Attempt: 1}, "令牌"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.ref.Validate()
			if err == nil {
				t.Fatal("非法身份被放行")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("报错没点出缺项 %q：%v", c.want, err)
			}
		})
	}
}

func TestResumePolicyVocab(t *testing.T) {
	for _, p := range AllResumePolicies() {
		if !p.Valid() {
			t.Fatalf("枚举里的 %q 不 Valid", p)
		}
	}
	if ResumePolicy("resume-forever").Valid() {
		t.Fatal("词表外的策略被判合法")
	}

	if err := ResumeUnsupported.CheckResume(); !errors.Is(err, ErrResumeUnsupported) {
		t.Fatalf("unsupported 必须报 ErrResumeUnsupported：%v", err)
	}
	for _, p := range []ResumePolicy{ResumeSameSession, ResumePortable} {
		if err := p.CheckResume(); err != nil {
			t.Fatalf("%q 应允许续跑：%v", p, err)
		}
	}
	if err := ResumePolicy("bogus").CheckResume(); err == nil || errors.Is(err, ErrResumeUnsupported) {
		t.Fatalf("词表外的策略必须报声明缺陷，而不是「不支持」：%v", err)
	}
}

func TestLifecycleVocab(t *testing.T) {
	for _, l := range AllLifecycles() {
		if !l.Valid() {
			t.Fatalf("枚举里的 %q 不 Valid", l)
		}
	}
	if Lifecycle("zombie").Valid() {
		t.Fatal("词表外的生命周期被判合法")
	}
	if LifecyclePending.Terminal() || LifecycleRunning.Terminal() {
		t.Fatal("pending/running 被判成终局")
	}
	for _, l := range []Lifecycle{
		LifecycleCompleted, LifecycleFailed, LifecycleTimeout,
		LifecycleCancelled, LifecycleRejected, LifecycleUnsupported,
	} {
		if !l.Terminal() {
			t.Fatalf("%q 应是终局态", l)
		}
	}
}

func TestCompletenessAndCertaintyVocab(t *testing.T) {
	if !CompletenessFull.Valid() || !CompletenessPartial.Valid() {
		t.Fatal("完整性词表内取值被判非法")
	}
	if Completeness("").Valid() {
		t.Fatal("完整性零值被判合法（零值不是词表值）")
	}
	if !CertaintyKnown.Valid() || !CertaintyUncertain.Valid() {
		t.Fatal("可知性词表内取值被判非法")
	}
	if Certainty("maybe").Valid() {
		t.Fatal("词表外的可知性被判合法")
	}
}

func TestResultValidate(t *testing.T) {
	cases := []struct {
		name   string
		result Result
		ok     bool
	}{
		{
			name:   "完整成功",
			result: Result{Lifecycle: LifecycleCompleted, Completeness: CompletenessFull, Certainty: CertaintyKnown},
			ok:     true,
		},
		{
			name: "部分完成带缺失面",
			result: Result{
				Lifecycle: LifecycleCompleted, Completeness: CompletenessPartial, Certainty: CertaintyKnown,
				Missing: []string{"security 检查未执行"},
			},
			ok: true,
		},
		{
			name: "部分完成缺缺失面",
			result: Result{
				Lifecycle: LifecycleCompleted, Completeness: CompletenessPartial, Certainty: CertaintyKnown,
			},
			ok: false,
		},
		{
			name: "完整的成功带缺失面",
			result: Result{
				Lifecycle: LifecycleCompleted, Completeness: CompletenessFull, Certainty: CertaintyKnown,
				Missing: []string{"不该出现"},
			},
			ok: false,
		},
		{
			name: "失败但有部分产出（partial 与 lifecycle 正交）",
			result: Result{
				Lifecycle: LifecycleFailed, Completeness: CompletenessPartial, Certainty: CertaintyKnown,
				Missing: []string{"未完成的检查"}, Reason: "boom",
			},
			ok: true,
		},
		{
			name: "超时但有部分产出",
			result: Result{
				Lifecycle: LifecycleTimeout, Completeness: CompletenessPartial, Certainty: CertaintyKnown,
				Missing: []string{"未跑完的范围"}, Reason: "会话墙钟到点",
			},
			ok: true,
		},
		{
			name: "取消但有部分产出",
			result: Result{
				Lifecycle: LifecycleCancelled, Completeness: CompletenessPartial, Certainty: CertaintyKnown,
				Missing: []string{"未跑完的范围"},
			},
			ok: true,
		},
		{
			name: "拒绝不得报 partial（未执行）",
			result: Result{
				Lifecycle: LifecycleRejected, Completeness: CompletenessPartial, Certainty: CertaintyKnown,
				Missing: []string{"x"}, Reason: "超出授权",
			},
			ok: false,
		},
		{
			name: "不支持不得报 partial（未执行）",
			result: Result{
				Lifecycle: LifecycleUnsupported, Completeness: CompletenessPartial, Certainty: CertaintyKnown,
				Missing: []string{"x"}, Reason: "缺能力",
			},
			ok: false,
		},
		{
			name: "执行中不得报 partial（尚未终局）",
			result: Result{
				Lifecycle: LifecycleRunning, Completeness: CompletenessPartial, Certainty: CertaintyKnown,
				Missing: []string{"x"},
			},
			ok: false,
		},
		{
			name:   "失败缺原因",
			result: Result{Lifecycle: LifecycleFailed, Completeness: CompletenessFull, Certainty: CertaintyKnown},
			ok:     false,
		},
		{
			name:   "超时缺原因",
			result: Result{Lifecycle: LifecycleTimeout, Completeness: CompletenessFull, Certainty: CertaintyKnown},
			ok:     false,
		},
		{
			name:   "拒绝缺原因",
			result: Result{Lifecycle: LifecycleRejected, Completeness: CompletenessFull, Certainty: CertaintyKnown},
			ok:     false,
		},
		{
			name:   "不支持缺原因",
			result: Result{Lifecycle: LifecycleUnsupported, Completeness: CompletenessFull, Certainty: CertaintyKnown},
			ok:     false,
		},
		{
			name: "未知缺原因",
			result: Result{
				Lifecycle: LifecycleCompleted, Completeness: CompletenessFull, Certainty: CertaintyUncertain,
			},
			ok: false,
		},
		{
			name: "失败且未知（本地失败、外部效果未知）",
			result: Result{
				Lifecycle: LifecycleFailed, Completeness: CompletenessFull, Certainty: CertaintyUncertain,
				Reason: "连接在提交后断开",
			},
			ok: true,
		},
		{
			name: "未知但有原因",
			result: Result{
				Lifecycle: LifecycleCompleted, Completeness: CompletenessFull, Certainty: CertaintyUncertain,
				Reason: "外部会话失联，结果待对账",
			},
			ok: true,
		},
		{
			name:   "词表外生命周期",
			result: Result{Lifecycle: "zombie", Completeness: CompletenessFull, Certainty: CertaintyKnown},
			ok:     false,
		},
		{
			name:   "完整性零值",
			result: Result{Lifecycle: LifecycleCompleted, Certainty: CertaintyKnown},
			ok:     false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.result.Validate()
			if c.ok && err != nil {
				t.Fatalf("合法结果被拒：%v", err)
			}
			if !c.ok && err == nil {
				t.Fatal("非法结果被放行")
			}
		})
	}
}

func TestLifecycleForStatus(t *testing.T) {
	cases := map[Status]Lifecycle{
		StatusCompleted: LifecycleCompleted,
		StatusFailed:    LifecycleFailed,
		StatusRefused:   LifecycleRejected,
	}
	for status, want := range cases {
		got, err := LifecycleForStatus(status)
		if err != nil {
			t.Fatalf("%q 映射失败：%v", status, err)
		}
		if got != want {
			t.Fatalf("%q 映射为 %q，期望 %q", status, got, want)
		}
	}
	if _, err := LifecycleForStatus(Status("unknown")); err == nil {
		t.Fatal("词表外回执状态被映射")
	}
}
