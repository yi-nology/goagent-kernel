package artifact

import (
	"fmt"
	"strings"

	"github.com/oekit/pkg/errors"
)

// ErrStaleRevision 工作区修订已过期（更旧的代次被拒收）。
var ErrStaleRevision = errors.New("artifact: 工作区修订已过期（旧代次被拒收）")

// ErrRevisionConflict 同一代次出现两个不同摘要（不可判定谁是真）。
var ErrRevisionConflict = errors.New("artifact: 同一工作区修订代次出现两个不同摘要")

// ErrWorkspaceMismatch 两个修订不属于同一工作区（身份/作用域/归属不同）。
var ErrWorkspaceMismatch = errors.New("artifact: 修订不属于同一工作区")

// WorkspaceRef 工作区身份：作用域 + 归属。
//
// `Scope` / `Owner` 是宿主词形（如 task/run/session/shared、租户/执行体），
// 本包不解释语义，只要求同一工作区的修订身份不可变。
type WorkspaceRef struct {
	// ID 工作区标识。
	ID string
	// Scope 作用域（宿主词形，可空）。
	Scope string
	// Owner 归属（宿主词形，可空）。
	Owner string
}

// Validate 判工作区身份是否自洽（ID 非空）。
func (w WorkspaceRef) Validate() error {
	if strings.TrimSpace(w.ID) == "" {
		return errors.New("artifact: 工作区引用缺 ID")
	}
	return nil
}

// WorkspaceRevision 工作区的一次**不可变修订**：身份 + 代次 + 内容摘要。
//
// 代次由存储侧铸造、同一工作区严格递增；摘要钉住这一版内容。审批/重跑
// 绑定 Revision，而不是绑定路径——路径被覆盖后旧修订仍然可判定。
type WorkspaceRevision struct {
	// Workspace 工作区身份。
	Workspace WorkspaceRef
	// Seq 修订代次（>0，同一工作区严格递增）。
	Seq uint64
	// Digest 该修订的内容摘要。
	Digest Digest
}

// Validate 判修订是否自洽（工作区非空、代次 >0、摘要合法）。
func (r WorkspaceRevision) Validate() error {
	if err := r.Workspace.Validate(); err != nil {
		return err
	}
	if r.Seq == 0 {
		return errors.New("artifact: 工作区修订缺代次（0 不是一次真实修订）")
	}
	if err := r.Digest.Validate(); err != nil {
		return errors.Wrap(err, "artifact: 工作区修订")
	}
	return nil
}

// CheckRevision 判 incoming 修订相对 current 是否可接受。
//
// 判据：
//   - 工作区身份/作用域/归属不同 ⇒ ErrWorkspaceMismatch；
//   - incoming.Seq < current.Seq ⇒ ErrStaleRevision（旧代次拒收）；
//   - 同代次但摘要不同 ⇒ ErrRevisionConflict（不可判定谁是真，拒收）；
//   - 同代次同摘要 ⇒ 幂等通过；更高代次 ⇒ 通过。
func CheckRevision(current, incoming WorkspaceRevision) error {
	if err := current.Validate(); err != nil {
		return errors.Wrap(err, "artifact: 当前修订")
	}
	if err := incoming.Validate(); err != nil {
		return errors.Wrap(err, "artifact: 待校验修订")
	}
	if current.Workspace != incoming.Workspace {
		return errors.Wrap(ErrWorkspaceMismatch, fmt.Sprintf(
			"artifact: 工作区不同（当前 %q，收到 %q）", current.Workspace.ID, incoming.Workspace.ID))
	}
	switch {
	case incoming.Seq < current.Seq:
		return errors.Wrap(ErrStaleRevision, fmt.Sprintf(
			"artifact: 工作区 %s 收到旧修订 %d（当前 %d）",
			incoming.Workspace.ID, incoming.Seq, current.Seq))
	case incoming.Seq == current.Seq && !incoming.Digest.Equal(current.Digest):
		return errors.Wrap(ErrRevisionConflict, fmt.Sprintf(
			"artifact: 工作区 %s 代次 %d 出现两个摘要",
			incoming.Workspace.ID, incoming.Seq))
	default:
		return nil
	}
}
