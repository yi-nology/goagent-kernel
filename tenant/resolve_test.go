package tenant

import (
	"context"
	"testing"

	"github.com/oekit/pkg/errors"
)

// TestResolve #654：三段判定的顺序与口径钉子（scoped=false 回落 declared；
// scoped=true fail-closed；声明与上下文冲突拒绝猜测）。
func TestResolve(t *testing.T) {
	// scoped=false：不强制租户，declared 原样回落（空 = 旧布局）
	if got, err := Resolve(context.Background(), false, ""); err != nil || got != "" {
		t.Fatalf("scoped=false 空声明: %q %v", got, err)
	}
	if got, err := Resolve(context.Background(), false, "legacy"); err != nil || got != "legacy" {
		t.Fatalf("scoped=false 声明回落: %q %v", got, err)
	}

	// scoped=true：ctx 必须带租户（fail-closed，不回落）
	if _, err := Resolve(context.Background(), true, ""); !errors.Is(err, ErrNoContext) {
		t.Fatalf("缺租户应 ErrNoContext: %v", err)
	}

	ctx := WithContext(context.Background(), Context{Tenant: "acme"})

	// scoped=true：取上下文租户
	if got, err := Resolve(ctx, true, ""); err != nil || got != "acme" {
		t.Fatalf("上下文租户: %q %v", got, err)
	}
	// declared 与 ctx 一致：放行
	if got, err := Resolve(ctx, true, "acme"); err != nil || got != "acme" {
		t.Fatalf("一致声明: %q %v", got, err)
	}
	// declared 与 ctx 不一致：ErrTenantMismatch（拒绝猜测）
	_, err := Resolve(ctx, true, "other")
	if !errors.Is(err, ErrTenantMismatch) {
		t.Fatalf("冲突声明应 ErrTenantMismatch: %v", err)
	}
}
