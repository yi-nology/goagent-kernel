package sideeffect

import (
	"regexp"
	"testing"

	"github.com/oekit/pkg/errors"
)

// TestMintHolderShape #693：持有者身份 = 128 位随机的小写 hex（32 字符）。
func TestMintHolderShape(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{32}$`)
	a := MintHolder()
	if !re.MatchString(a) {
		t.Fatalf("持有者身份应是 32 位小写 hex，实得 %q", a)
	}
	b := MintHolder()
	if a == b {
		t.Fatal("两次铸造必须不重合（ABA 封死的前提）")
	}
}

// TestTryMintHolder #693：可判定失败的入口返回 error 形态且凭据形状一致。
func TestTryMintHolder(t *testing.T) {
	v, err := TryMintHolder()
	if err != nil {
		t.Fatalf("铸造不应失败: %v", err)
	}
	re := regexp.MustCompile(`^[0-9a-f]{32}$`)
	if !re.MatchString(v) {
		t.Fatalf("可判定入口的凭据形状应与 panic 入口逐字一致，实得 %q", v)
	}
}

// TestMintHolderErrorSentinel #693：失败形态是可判错误（不是 panic 之外的无信号）。
func TestMintHolderErrorSentinel(t *testing.T) {
	if ErrMintHolder == nil {
		t.Fatal("必须有可判的铸造失败哨兵")
	}
	// 哨兵与其它 sideeffect 哨兵不同一：铸造失败不是「动作非法」也不是「闸故障」。
	if errors.Is(ErrMintHolder, ErrInvalidAction) || errors.Is(ErrInvalidAction, ErrMintHolder) {
		t.Fatal("铸造失败哨兵不得与动作非法哨兵同形")
	}
}
