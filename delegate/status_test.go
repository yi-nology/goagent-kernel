package delegate

import (
	"testing"

	"github.com/yi-nology/goagent-kernel/contract"
)

// TestToContractStatus #652：生命周期 → contract 状态词的映射口径钉子。
// 下游 trace 曾各拼一张含 delegate 词的合并终态表，映射单源后随升级删表。
func TestToContractStatus(t *testing.T) {
	tests := []struct {
		lc   Lifecycle
		want string
	}{
		{LifecycleCompleted, contract.StatusSucceeded},
		{LifecycleFailed, contract.StatusFailed},
		{LifecycleRejected, contract.StatusFailed},
		{LifecycleUnsupported, contract.StatusFailed},
		{LifecycleTimeout, contract.StatusTimedOut},
		{LifecycleCancelled, contract.StatusCancelled},
		{LifecyclePending, contract.StatusRunning},
		{LifecycleRunning, contract.StatusRunning},
		{Lifecycle("词表外"), contract.StatusRunning},
	}
	for _, tt := range tests {
		if got := ToContractStatus(tt.lc); got != tt.want {
			t.Errorf("ToContractStatus(%q) = %q，want %q", tt.lc, got, tt.want)
		}
	}
	// 映射与终局判定同口径：映射为 running ⇔ 非终局（词表外取值除外）
	for _, lc := range AllLifecycles() {
		terminal := lc.Terminal()
		mapped := ToContractStatus(lc)
		if terminal == (mapped == contract.StatusRunning) && lc.Valid() {
			t.Errorf("%q: Terminal=%v 与映射 %q 口径不一致", lc, terminal, mapped)
		}
	}
}
