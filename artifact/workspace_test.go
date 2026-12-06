package artifact

import (
	"testing"

	"github.com/oekit/pkg/errors"
)

func rev(seq uint64, content string) WorkspaceRevision {
	return WorkspaceRevision{
		Workspace: WorkspaceRef{ID: "ws-1", Scope: "run", Owner: "host"},
		Seq:       seq,
		Digest:    NewDigest([]byte(content)),
	}
}

func TestWorkspaceRefValidate(t *testing.T) {
	if err := (WorkspaceRef{ID: "ws-1"}).Validate(); err != nil {
		t.Fatalf("合法工作区被拒：%v", err)
	}
	if err := (WorkspaceRef{ID: "  "}).Validate(); err == nil {
		t.Fatal("空 ID 被放行")
	}
}

func TestWorkspaceRevisionValidate(t *testing.T) {
	if err := rev(1, "v1").Validate(); err != nil {
		t.Fatalf("合法修订被拒：%v", err)
	}
	bad := []WorkspaceRevision{
		{Workspace: WorkspaceRef{ID: "ws-1"}, Seq: 1},
		{Workspace: WorkspaceRef{ID: "ws-1"}, Seq: 0, Digest: NewDigest(nil)},
		{Workspace: WorkspaceRef{}, Seq: 1, Digest: NewDigest(nil)},
	}
	for _, r := range bad {
		if err := r.Validate(); err == nil {
			t.Errorf("%+v 被放行", r)
		}
	}
}

func TestCheckRevision(t *testing.T) {
	cur := rev(2, "v2")
	if err := CheckRevision(cur, rev(3, "v3")); err != nil {
		t.Fatalf("更高代次必须通过：%v", err)
	}
	if err := CheckRevision(cur, cur); err != nil {
		t.Fatalf("同代次同摘要必须幂等通过：%v", err)
	}
	if err := CheckRevision(cur, rev(1, "v1")); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("旧代次必须报 ErrStaleRevision，实得 %v", err)
	}
	if err := CheckRevision(cur, rev(2, "other")); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("同代次不同摘要必须报 ErrRevisionConflict，实得 %v", err)
	}
	other := rev(3, "v3")
	other.Workspace.Owner = "other-owner"
	if err := CheckRevision(cur, other); !errors.Is(err, ErrWorkspaceMismatch) {
		t.Fatalf("工作区身份不同必须报 ErrWorkspaceMismatch，实得 %v", err)
	}
	if err := CheckRevision(WorkspaceRevision{}, cur); err == nil {
		t.Fatal("非法当前修订必须报错")
	}
	if err := CheckRevision(cur, WorkspaceRevision{}); err == nil {
		t.Fatal("非法待校验修订必须报错")
	}
}
