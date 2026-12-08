// adopt_contract_test.go —— 套件 ↔ 本仓参考实现对账（issue #631）。
//
// MemoryAuthority 是本仓的权威参考实现：它接 ownershiptest 全量场景
// （「套件 ↔ 本仓参考实现」惯例，对齐 #607 修复后的 boardtest / sidetest
// 形态）。套件判据漂移或参考实现退化，这里第一个红；下游持久化权威实现
// 按同款形态接入自己的 CI（接入判据见套件包注释与 docs/CONTRACT-ADOPTION.md）。
package ownership_test

import (
	"testing"

	"github.com/yi-nology/goagent-kernel/ownership"
	"github.com/yi-nology/goagent-kernel/ownership/ownershiptest"
)

func TestAuthorityContractOnMemoryAuthority(t *testing.T) {
	ownershiptest.Run(t, func(t *testing.T) ownership.Authority {
		a, err := ownership.NewMemoryAuthority(ownership.RegionMap{
			"d-1": "region-a",
			"d-2": "region-b",
		})
		if err != nil {
			t.Fatalf("构造 MemoryAuthority 失败: %v", err)
		}
		return a
	})
}
