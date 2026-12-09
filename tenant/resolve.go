package tenant

import (
	"context"

	"github.com/oekit/pkg/errors"
)

// ErrTenantMismatch 写入声明的租户与上下文租户不一致（同一份写入不能有
// 两个租户结论——拒绝猜测）。存储适配器落库前用 [Resolve] 裁决，双份私有
// 哨兵（pgstore/sqliteadapter 各一个）随收编删除、errors.Is 归一到本哨兵。
var ErrTenantMismatch = errors.New("tenant: 声明的租户与上下文租户不一致")

// Resolve 解析本次操作的存储租户（issue #654，三段判定，顺序不可改）：
//
//  1. scoped=false ⇒ 返回 declared（空 = 旧布局 / 单租户命名空间）；
//  2. scoped=true ⇒ ctx 必须带租户（[Require]，缺 ⇒ ErrNoContext——
//     fail-closed，不回落默认命名空间）；
//  3. scoped=true 且 declared 非空且与 ctx 不一致 ⇒ [ErrTenantMismatch]。
//
// 第三个参数是「**声明的租户**」，不是「回落值」：scoped=false 时它才是
// 回落值（默认形态取动作/事件自带的 Tenant）。
//
// 判据单源说明：下游两个参考存储适配器（pgstore/sqliteadapter）此前各带
// 一份逐字相同的私有 resolveTenant，且各养一个同名 ErrTenantMismatch
// 哨兵——同一份写入的两个租户结论必须只有一个主人，收编后 errors.Is
// 跨适配器判定到同一哨兵。
func Resolve(ctx context.Context, scoped bool, declared string) (string, error) {
	if !scoped {
		return declared, nil
	}
	c, err := Require(ctx)
	if err != nil {
		return "", err
	}
	if declared != "" && declared != c.Tenant {
		return "", errors.Wrap(ErrTenantMismatch,
			"写入声明的租户与上下文租户不一致（拒绝猜测）",
			"declared", declared, "context", c.Tenant)
	}
	return c.Tenant, nil
}
