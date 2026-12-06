package artifact

import (
	"fmt"
	"strings"

	"github.com/oekit/pkg/errors"
)

// ErrDigestMismatch 内容摘要与引用不符（拒绝使用，不静默放行）。
var ErrDigestMismatch = errors.New("artifact: 内容摘要与引用不符（拒绝使用）")

// ErrStaleRef 同一产物的引用已指向更新的摘要（旧引用过期）。
var ErrStaleRef = errors.New("artifact: 产物引用已过期（同一 ID 已有更新摘要）")

// ErrRefMismatch 两个引用不属于同一对象（ID 不同，不可比较新旧）。
var ErrRefMismatch = errors.New("artifact: 引用不属于同一对象")

// Ref 产物的**不可变引用**：身份 + 内容摘要。
//
// 它指向具体内容，不指向可覆盖路径——审批/重跑/报告引用都必须用 Ref，
// 不能用 `report.md` 这种路径（路径会被覆盖，引用就失去对应关系）。
type Ref struct {
	// ID 产物身份（由存储侧铸造；同一 ID 的摘要一旦变化即旧引用过期）。
	ID string
	// Digest 内容摘要（不可变）。
	Digest Digest
}

// NewRef 用内容计算一个引用（ID 由调用方/存储侧给定）。
func NewRef(id string, content []byte) Ref {
	return Ref{ID: id, Digest: NewDigest(content)}
}

// Validate 判引用是否自洽（ID 非空、摘要合法）。
func (r Ref) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return errors.New("artifact: 产物引用缺 ID（没有身份就无法判新旧）")
	}
	if err := r.Digest.Validate(); err != nil {
		return errors.Wrap(err, "artifact: 产物引用")
	}
	return nil
}

// CheckContent 校验内容与引用一致；不一致返回 ErrDigestMismatch。
//
// 消费/读取前必须调用（或由存储实现的 Get 调用）：摘要不匹配还继续使用，
// 等于把「被覆盖/损坏的内容」当成审批过的内容。
func CheckContent(ref Ref, content []byte) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	actual := NewDigest(content)
	if !ref.Digest.Equal(actual) {
		return errors.Wrap(ErrDigestMismatch, fmt.Sprintf(
			"artifact: 产物 %s 期望 %s，实际 %s", ref.ID, ref.Digest, actual))
	}
	return nil
}

// CheckCurrent 判 incoming 是否仍是 current 这一版。
//
// `current` 是存储侧记录的最新引用。判据：
//   - ID 不同 ⇒ ErrRefMismatch（不是新旧问题，是两个对象）；
//   - 同 ID 摘要不同 ⇒ ErrStaleRef（incoming 不是当前这一版）；
//   - 摘要相同 ⇒ 幂等通过（重复引用同一版是合法重放）。
func CheckCurrent(current, incoming Ref) error {
	if err := current.Validate(); err != nil {
		return errors.Wrap(err, "artifact: 当前引用")
	}
	if err := incoming.Validate(); err != nil {
		return errors.Wrap(err, "artifact: 待校验引用")
	}
	if current.ID != incoming.ID {
		return errors.Wrap(ErrRefMismatch, fmt.Sprintf(
			"artifact: 引用 ID 不同（当前 %q，收到 %q）", current.ID, incoming.ID))
	}
	if !current.Digest.Equal(incoming.Digest) {
		return errors.Wrap(ErrStaleRef, fmt.Sprintf(
			"artifact: 产物 %s 的旧摘要 %s 已过期（当前 %s）",
			incoming.ID, incoming.Digest, current.Digest))
	}
	return nil
}
