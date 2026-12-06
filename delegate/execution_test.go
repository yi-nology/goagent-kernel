package delegate

import (
	"strings"
	"testing"

	"github.com/oekit/pkg/errors"
)

func refForTest() ExecutionRef {
	return ExecutionRef{
		ExecutionID:       "exec-1",
		AttemptID:         2,
		SessionID:         "sess-host",
		ExternalSessionID: "sess-ext",
		Token:             "tok-2",
	}
}

// TestExecutionRefValidate 身份四元组自洽性：缺任何一个必填项都拒。
//
// 零值 AttemptID 是「没有铸造过」，不是「第一次尝试」——放它通过会让
// 任何零值身份都被当成当前 Attempt。
func TestExecutionRefValidate(t *testing.T) {
	if err := refForTest().Validate(); err != nil {
		t.Fatalf("完整身份不该报错: %v", err)
	}
	bad := []struct {
		name string
		ref  ExecutionRef
	}{
		{"缺 ExecutionID", ExecutionRef{AttemptID: 1, Token: "t"}},
		{"ExecutionID 只有空白", ExecutionRef{ExecutionID: "  ", AttemptID: 1, Token: "t"}},
		{"零值 AttemptID", ExecutionRef{ExecutionID: "e", Token: "t"}},
		{"缺 Token", ExecutionRef{ExecutionID: "e", AttemptID: 1}},
		{"Token 只有空白", ExecutionRef{ExecutionID: "e", AttemptID: 1, Token: " \t"}},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			if err := c.ref.Validate(); err == nil {
				t.Fatal("不自洽的身份必须报错")
			}
		})
	}
	// 会话字段可空：没有会话概念的执行体是合法形态。
	if err := (ExecutionRef{ExecutionID: "e", AttemptID: 1, Token: "t"}).Validate(); err != nil {
		t.Fatalf("会话字段可空: %v", err)
	}
}

// TestExecutionRefSameAttempt 同一次尝试只认三元组；两个会话字段同名也不
// 代表同一次尝试（它们是两个命名空间）。
func TestExecutionRefSameAttempt(t *testing.T) {
	a := refForTest()
	b := a
	b.SessionID = "other-host"
	b.ExternalSessionID = "other-ext"
	if !a.SameAttempt(b) {
		t.Fatal("会话字段不参与同一次尝试的判定")
	}
	cases := []struct {
		name   string
		mutate func(*ExecutionRef)
	}{
		{"换 ExecutionID", func(r *ExecutionRef) { r.ExecutionID = "exec-2" }},
		{"换 AttemptID", func(r *ExecutionRef) { r.AttemptID++ }},
		{"换 Token", func(r *ExecutionRef) { r.Token = "tok-3" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := a
			c.mutate(&b)
			if a.SameAttempt(b) {
				t.Fatal("三元组任一不同都不得判为同一次尝试")
			}
		})
	}
}

// TestCheckAttempt 当前尝试放行，陈旧尝试报 ErrStaleAttempt，坏身份先报错。
func TestCheckAttempt(t *testing.T) {
	cur := refForTest()
	if err := CheckAttempt(cur, cur); err != nil {
		t.Fatalf("当前尝试必须放行: %v", err)
	}
	stale := cur
	stale.AttemptID++
	err := CheckAttempt(cur, stale)
	if !errors.Is(err, ErrStaleAttempt) {
		t.Fatalf("陈旧尝试必须报 ErrStaleAttempt，实得 %v", err)
	}
	if strings.Contains(err.Error(), cur.Token) {
		t.Fatalf("错误文本不得携带令牌（凭据不进日志）: %v", err)
	}
	var zero ExecutionRef
	if err := CheckAttempt(cur, zero); err == nil || errors.Is(err, ErrStaleAttempt) {
		t.Fatalf("坏身份应先报身份错误而不是陈旧: %v", err)
	}
}

// TestLifecycleVocab Valid / Terminal / AllLifecycles 三者必须一致。
func TestLifecycleVocab(t *testing.T) {
	all := AllLifecycles()
	if len(all) != 8 {
		t.Fatalf("生命周期应恰为 8 个，实得 %d: %v", len(all), all)
	}
	seen := map[Lifecycle]bool{}
	for _, l := range all {
		if !l.Valid() {
			t.Errorf("AllLifecycles 里的 %q 必须 Valid", l)
		}
		if seen[l] {
			t.Errorf("AllLifecycles 出现重复取值 %q", l)
		}
		seen[l] = true
	}
	for _, l := range []Lifecycle{LifecyclePending, LifecycleRunning, LifecycleCompleted,
		LifecycleFailed, LifecycleTimeout, LifecycleCancelled, LifecycleRejected,
		LifecycleUnsupported} {
		if !seen[l] {
			t.Errorf("AllLifecycles 漏掉了合法状态 %q", l)
		}
	}
	for _, l := range []Lifecycle{"", "done", "succeeded", "OK"} {
		if l.Valid() {
			t.Errorf("词表外取值 %q 不得 Valid", l)
		}
	}
	// 终局集必须与 ADR 的三轴口径一致：Pending / Running 不是终局，其余六个是。
	for _, l := range all {
		want := l != LifecyclePending && l != LifecycleRunning
		if l.Terminal() != want {
			t.Errorf("%q.Terminal() = %v，期望 %v", l, l.Terminal(), want)
		}
	}
	// 返回的是副本：一次写入不得污染后续调用。
	all[0] = Lifecycle("hacked")
	if AllLifecycles()[0] != LifecyclePending {
		t.Fatal("AllLifecycles 返回了共享切片")
	}
}

// TestCompletenessVocab 完整性词表：只有两项，且零值不合法。
func TestCompletenessVocab(t *testing.T) {
	all := AllCompletenesses()
	if len(all) != 2 {
		t.Fatalf("完整性应恰为 2 个，实得 %d: %v", len(all), all)
	}
	for _, c := range all {
		if !c.Valid() {
			t.Errorf("%q 必须 Valid", c)
		}
	}
	for _, c := range []Completeness{"", "done", "full-ish"} {
		if c.Valid() {
			t.Errorf("词表外取值 %q 不得 Valid", c)
		}
	}
	all[0] = Completeness("hacked")
	if AllCompletenesses()[0] != CompletenessFull {
		t.Fatal("AllCompletenesses 返回了共享切片")
	}
}

// TestCertaintyVocab 可知性词表：零值不合法（必须显式声明）。
func TestCertaintyVocab(t *testing.T) {
	all := AllCertainties()
	if len(all) != 2 {
		t.Fatalf("可知性应恰为 2 个，实得 %d: %v", len(all), all)
	}
	for _, c := range all {
		if !c.Valid() {
			t.Errorf("%q 必须 Valid", c)
		}
	}
	for _, c := range []Certainty{"", "unknown", "maybe"} {
		if c.Valid() {
			t.Errorf("词表外取值 %q 不得 Valid", c)
		}
	}
}

// TestResumePolicy 续跑声明：只认显式 Supported；空值 / 词表外都报错。
func TestResumePolicy(t *testing.T) {
	if !ResumeSupported.Allows() || ResumeUnsupported.Allows() {
		t.Fatal("只有 Supported 允许续跑")
	}
	if err := CheckResume(ResumeSupported); err != nil {
		t.Fatalf("Supported 必须放行: %v", err)
	}
	if err := CheckResume(ResumeUnsupported); !errors.Is(err, ErrResumeUnsupported) {
		t.Fatalf("Unsupported 必须报 ErrResumeUnsupported，实得 %v", err)
	}
	var empty ResumePolicy
	if err := CheckResume(empty); err == nil || errors.Is(err, ErrResumeUnsupported) {
		t.Fatalf("空声明应报「不在词表内」而不是「不支持续跑」: %v", err)
	}
	if len(AllResumePolicies()) != 2 {
		t.Fatal("续跑词表应恰为 2 个")
	}
	all := AllResumePolicies()
	all[0] = ResumePolicy("hacked")
	if AllResumePolicies()[0] != ResumeSupported {
		t.Fatal("AllResumePolicies 返回了共享切片")
	}
}

// TestCapabilitiesValidate 能力矩阵唯一必填项是 Resume：留空不合法。
func TestCapabilitiesValidate(t *testing.T) {
	var zero Capabilities
	if err := zero.Validate(); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("空续跑声明必须报错且指向写法，实得 %v", err)
	}
	good := Capabilities{Resume: ResumeUnsupported}
	if err := good.Validate(); err != nil {
		t.Fatalf("显式 Unsupported 是合法声明: %v", err)
	}
	bad := Capabilities{Resume: ResumePolicy("maybe")}
	if err := bad.Validate(); err == nil {
		t.Fatal("词表外续跑声明必须报错")
	}
}
