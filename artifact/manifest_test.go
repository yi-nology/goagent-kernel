package artifact

import (
	"testing"

	"github.com/oekit/pkg/errors"
)

func entry(path, content string) Entry {
	return Entry{Path: path, Digest: NewDigest([]byte(content)), Size: int64(len(content)), MIME: "text/plain"}
}

func TestNewManifest(t *testing.T) {
	m, err := NewManifest([]Entry{entry("a.txt", "a"), entry("b.txt", "b")})
	if err != nil {
		t.Fatalf("合法清单被拒：%v", err)
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("合法清单校验失败：%v", err)
	}
	if !m.Digest.Valid() {
		t.Fatal("总摘要不合法")
	}
}

func TestManifestDigestIsOrderIndependent(t *testing.T) {
	a := entry("a.txt", "a")
	b := entry("b.txt", "b")
	m1, err := NewManifest([]Entry{a, b})
	if err != nil {
		t.Fatal(err)
	}
	m2, err := NewManifest([]Entry{b, a})
	if err != nil {
		t.Fatal(err)
	}
	if !m1.Digest.Equal(m2.Digest) {
		t.Fatalf("条目顺序改变了总摘要：%s vs %s", m1.Digest, m2.Digest)
	}
}

func TestManifestTamperRejected(t *testing.T) {
	m, err := NewManifest([]Entry{entry("a.txt", "a")})
	if err != nil {
		t.Fatal(err)
	}
	tamperedDigest := m
	tamperedDigest.Entries = []Entry{entry("a.txt", "changed")}
	if err := tamperedDigest.Validate(); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("改条目摘要必须报 ErrDigestMismatch，实得 %v", err)
	}
	tamperedSize := m
	tamperedSize.Entries = []Entry{{Path: "a.txt", Digest: m.Entries[0].Digest, Size: 999}}
	if err := tamperedSize.Validate(); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("改条目大小必须报 ErrDigestMismatch，实得 %v", err)
	}
	badTotal := m
	badTotal.Digest = NewDigest([]byte("other"))
	if err := badTotal.Validate(); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("改总摘要必须报 ErrDigestMismatch，实得 %v", err)
	}
}

func TestManifestRejectsBadEntries(t *testing.T) {
	if _, err := NewManifest(nil); !errors.Is(err, ErrEmptyManifest) {
		t.Fatalf("空清单必须报 ErrEmptyManifest，实得 %v", err)
	}
	if _, err := NewManifest([]Entry{entry("a", "a"), entry("a", "b")}); err == nil {
		t.Fatal("重复路径被放行")
	}
	for _, p := range []string{"", "/abs", "../x", "a/../b", "a//b", "."} {
		if _, err := NewManifest([]Entry{{Path: p, Digest: NewDigest(nil)}}); err == nil {
			t.Errorf("非法路径 %q 被放行", p)
		}
	}
	if _, err := NewManifest([]Entry{{Path: "a", Digest: NewDigest(nil), Size: -1}}); err == nil {
		t.Fatal("负大小被放行")
	}
	if _, err := NewManifest([]Entry{{Path: "a"}}); err == nil {
		t.Fatal("零摘要被放行")
	}
	if err := (Manifest{}).Validate(); !errors.Is(err, ErrEmptyManifest) {
		t.Fatalf("零清单 Validate 必须报 ErrEmptyManifest，实得 %v", err)
	}
	if err := (Manifest{Entries: []Entry{entry("a", "a")}}).Validate(); err == nil {
		t.Fatal("零总摘要被放行")
	}
}
