// fault_test.go —— fault-injection 层的产物与工作区完整性注入形态（K-04 / issue #608）。
//
// 把最贵的完整性破坏形态（Manifest 条目/总摘要篡改、同一工作区同代次异摘要冲突、
// 旧代回退）提升进 make fault-injection 层，红时不被全量单测淹没。
package artifact

import (
	"testing"

	"github.com/oekit/pkg/errors"
)

// TestFaultArtifactManifestTamperRejected K-04 故障注入：清单条目摘要、大小或
// 总摘要任一被篡改，Validate 必须报 ErrDigestMismatch（不得把被改过的产物放行）。
func TestFaultArtifactManifestTamperRejected(t *testing.T) {
	m, err := NewManifest([]Entry{
		entry("report.json", `{"ok":true}`),
		entry("diff.patch", "+line\n"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 篡改单条内容摘要
	badEntry := m
	badEntry.Entries = append([]Entry(nil), m.Entries...)
	badEntry.Entries[0].Digest = NewDigest([]byte(`{"ok":false}`))
	if err := badEntry.Validate(); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("条目摘要被篡改必须报 ErrDigestMismatch，实得 %v", err)
	}

	// 篡改单条字节大小
	badSize := m
	badSize.Entries = append([]Entry(nil), m.Entries...)
	badSize.Entries[1].Size += 10
	if err := badSize.Validate(); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("条目大小被篡改必须报 ErrDigestMismatch，实得 %v", err)
	}

	// 篡改清单总摘要
	badTotal := m
	badTotal.Digest = NewDigest([]byte("forged-manifest"))
	if err := badTotal.Validate(); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("清单总摘要被篡改必须报 ErrDigestMismatch，实得 %v", err)
	}
}

// TestFaultArtifactRevisionConflictAndStaleRejected K-04 故障注入：
// 同工作区同代次出现不同摘要（写分叉）必须报 ErrRevisionConflict；
// 旧代次迟到写必须报 ErrStaleRevision；跨工作区混用必须报 ErrWorkspaceMismatch。
func TestFaultArtifactRevisionConflictAndStaleRejected(t *testing.T) {
	cur := rev(5, "authoritative-state")

	// 同代次异摘要：必须报冲突，不得静默任选其一
	if err := CheckRevision(cur, rev(5, "divergent-state")); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("同代次异摘要必须报 ErrRevisionConflict，实得 %v", err)
	}
	// 旧代次迟到写：必须拒收，不得回退覆盖
	if err := CheckRevision(cur, rev(4, "old-state")); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("旧代次写必须报 ErrStaleRevision，实得 %v", err)
	}
	// 不同工作区身份：不得混为一谈
	foreign := rev(6, "next-state")
	foreign.Workspace.ID = "ws-other"
	if err := CheckRevision(cur, foreign); !errors.Is(err, ErrWorkspaceMismatch) {
		t.Fatalf("不同工作区修订不得通过比较，实得 %v", err)
	}
}
