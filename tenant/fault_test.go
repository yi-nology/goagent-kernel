// fault_test.go —— 配额判定的坏声明注入。
//
// 宿主声明一份「上限为负」的坏配额时，方向必须是 fail-closed：
// 负上限不得被当成「不设限」，剩余额度不得反向虚报，Enforce 必须报超限。
package tenant

import (
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/cost"
)

// TestFaultNegativeQuotaLimitNeverGrantsHeadroom 故障注入：配额上限为负
// （聚合回绕 / 手工坏账 / 声明写错）。
//
// 期望失败形态（坏实现必红）：
//   - 把非正上限当「不设限」跳过 ⇒ Judge 返回空 ⇒ 用量全额放行；
//   - 按 limit-used 算剩余 ⇒ 负上限反而给出「正余额」；
//   - Enforce 吞掉超限结论 ⇒ 宿主拿到 nil。
//
// 正确形态：负上限显式判超限（连零用量也超），剩余额度钳位 0，
// Enforce 报 ErrQuotaExceeded。
func TestFaultNegativeQuotaLimitNeverGrantsHeadroom(t *testing.T) {
	const kind = cost.KindInputTokens
	q := Quota{Max: map[cost.Kind]int64{kind: -1}}
	used := cost.Total{Amounts: map[cost.Kind]int64{kind: 0}} // 零用量也不得放行

	got := q.Judge(used)
	if len(got) != 1 || got[0].Kind != kind || got[0].Max != -1 {
		t.Fatalf("负上限必须显式判超限，实得 %+v", got)
	}
	if rem := q.Remaining(used); rem[kind] != 0 {
		t.Fatalf("负上限的剩余额度必须为 0（不得反向虚报 %d）", rem[kind])
	}

	src := fakeSource{limits: map[string]Quota{"acme": q}}
	err := Enforce(src, Context{Tenant: "acme"}, used)
	if !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("负上限必须经 Enforce 报 ErrQuotaExceeded（fail-closed），实得 %v", err)
	}
}
