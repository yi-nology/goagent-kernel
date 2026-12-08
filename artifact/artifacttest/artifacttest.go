// Package artifacttest 产物内容解析器的**共享契约套件**。
//
// 生命周期: Experimental（v0.82.0 定级）——本包仍会改、删、拆，不承诺兼容。
//
// K-04（artifact）只定义契约与判据，不存内容；宿主的 Artifact Store 负责存储。
// 本套件给一个最小可复跑的验收面：
//
//   - 解析器读出的内容必须与引用摘要相符（不一致即红）；
//   - 未知引用必须 fail-closed（返回错误，不得凭空返回内容）。
//
// 套件只判语义，不提供存储实现——宿主把 `Resolve` 接到自己的 Store 上，
// 用自己的样本跑一遍。硬失败不跳过：显式接入套件＝声明「我的解析器要满足
// 摘要完整性」。
// # 接入契约（统一判据，issue #635）
//
//   - **入口清单**：`Run`（唯一入口：逐样本判「解析结果与引用摘要相符」+
//     未知引用 fail-closed）。样本至少覆盖「正常内容」与「空内容」两态。
//
//   - **硬失败口径**：入口一律 `t.Fatalf`，不 `t.Skip`。
//
//   - **最小适配样板**：
//
//     res := artifacttest.Map(map[string]string{"sha256-abc": "payload"})
//     artifacttest.Run(t, myResolver, artifacttest.Sample{Ref: ref, Content: "payload"})
package artifacttest

import (
	"context"
	"fmt"
	"testing"

	"github.com/yi-nology/goagent-kernel/artifact"
)

// Resolver 被测的产物内容解析器（宿主实现）。
type Resolver interface {
	// Resolve 按引用读取内容；未知引用必须返回错误。
	Resolve(ctx context.Context, ref artifact.Ref) ([]byte, error)
}

// Sample 一条合成样本：引用 + 期望内容。
type Sample struct {
	Ref     artifact.Ref
	Content []byte
}

// Run 跑共享契约套件。
func Run(t *testing.T, resolver Resolver, samples ...Sample) {
	t.Helper()
	if resolver == nil {
		t.Fatal("Resolver 为 nil——接入套件必须提供解析器")
	}
	if len(samples) == 0 {
		t.Fatal("没有样本——空断言不是通过")
	}
	for i, s := range samples {
		s := s
		t.Run(fmt.Sprintf("sample_%d_%s", i, s.Ref.ID), func(t *testing.T) {
			if err := checkSample(resolver, s); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("unknown_ref_fails_closed", func(t *testing.T) {
		if err := checkUnknown(resolver); err != nil {
			t.Fatal(err)
		}
	})
}

func checkSample(resolver Resolver, s Sample) error {
	if err := artifact.CheckContent(s.Ref, s.Content); err != nil {
		return fmt.Errorf("样本自身不自洽：%w", err)
	}
	got, err := resolver.Resolve(context.Background(), s.Ref)
	if err != nil {
		return fmt.Errorf("解析 %s 失败：%w", s.Ref.ID, err)
	}
	if err := artifact.CheckContent(s.Ref, got); err != nil {
		return fmt.Errorf("解析结果与引用不符：%w", err)
	}
	return nil
}

func checkUnknown(resolver Resolver) error {
	ref := artifact.NewRef("artifacttest:missing", []byte("missing"))
	got, err := resolver.Resolve(context.Background(), ref)
	if err != nil {
		return nil // fail-closed：任何错误都可接受
	}
	return fmt.Errorf("未知引用 %s 返回了内容（%d 字节）——必须报错", ref.ID, len(got))
}

// Map 内存内容表：测试替身（不是存储实现，不提供跨进程/摘要校验）。
type Map map[string][]byte

// Resolve 按 ID 取内容；未知 ID 报错。
func (m Map) Resolve(ctx context.Context, ref artifact.Ref) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	content, ok := m[ref.ID]
	if !ok {
		return nil, fmt.Errorf("artifacttest: 未知引用 %s", ref.ID)
	}
	return content, nil
}
