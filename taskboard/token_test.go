package taskboard

import (
	"strings"
	"testing"
)

// TestMintLeaseToken #655：令牌形态契约钉子——tok- 前缀 + 16 字节 hex
// （32 字符）⇒ 总长 36；两次铸造不重合（随机性冒烟）。
func TestMintLeaseToken(t *testing.T) {
	tok, err := MintLeaseToken()
	if err != nil {
		t.Fatalf("MintLeaseToken err = %v", err)
	}
	if !strings.HasPrefix(tok, "tok-") || len(tok) != len("tok-")+32 {
		t.Fatalf("形态应为 tok-+32hex: %q（len=%d）", tok, len(tok))
	}
	tok2, err := MintLeaseToken()
	if err != nil {
		t.Fatalf("第二次铸造 err = %v", err)
	}
	if tok == tok2 {
		t.Fatalf("两次铸造不应重合: %q", tok)
	}
}
