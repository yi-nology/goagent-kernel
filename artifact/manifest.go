package artifact

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/oekit/pkg/errors"
)

// ErrEmptyManifest 产物清单为空（没有条目就没有产物，拒收）。
var ErrEmptyManifest = errors.New("artifact: 产物清单为空")

// Entry 清单条目：一个逻辑路径 + 内容摘要（+ 可选大小/MIME）。
//
// Path 是**产物内部**的相对路径（不是宿主文件系统路径）：绝对路径与 `..`
// 一律拒收——清单是逻辑清单，不是逃逸入口。
type Entry struct {
	// Path 产物内部相对路径。
	Path string
	// Digest 该条目内容摘要。
	Digest Digest
	// Size 字节数（>=0；未知写 0，不写负值）。
	Size int64
	// MIME 媒体类型（可空，宿主词形）。
	MIME string
}

// Validate 判条目是否自洽。
func (e Entry) Validate() error {
	if err := validateManifestPath(e.Path); err != nil {
		return err
	}
	if err := e.Digest.Validate(); err != nil {
		return errors.Wrap(err, "artifact: 清单条目 "+e.Path)
	}
	if e.Size < 0 {
		return fmt.Errorf("artifact: 清单条目 %s 的大小为负（%d）", e.Path, e.Size)
	}
	return nil
}

func validateManifestPath(p string) error {
	if strings.TrimSpace(p) == "" {
		return errors.New("artifact: 清单条目缺路径")
	}
	if strings.HasPrefix(p, "/") {
		return fmt.Errorf("artifact: 清单条目 %q 是绝对路径（清单只收产物内部相对路径）", p)
	}
	if path.Clean(p) != p || p == "." {
		return fmt.Errorf("artifact: 清单条目 %q 不是规范相对路径", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return fmt.Errorf("artifact: 清单条目 %q 含 ..（穿出产物根）", p)
		}
	}
	return nil
}

// Manifest 产物清单：条目集 + 总摘要。
//
// 总摘要由条目**规范化后**计算（按 Path 排序 + 固定字段序），因此同一组
// 条目无论写入顺序如何都得到同一个总摘要——这是「清单身份」的可比性前提。
type Manifest struct {
	// Entries 条目集（顺序不参与身份；Validate 会按 Path 校验重复）。
	Entries []Entry
	// Digest 总摘要（由 NewManifest 计算；Validate 会重算核对）。
	Digest Digest
}

// NewManifest 校验条目并计算总摘要。
func NewManifest(entries []Entry) (Manifest, error) {
	if len(entries) == 0 {
		return Manifest{}, ErrEmptyManifest
	}
	cp := append([]Entry(nil), entries...)
	if err := validateEntries(cp); err != nil {
		return Manifest{}, err
	}
	digest, err := computeManifestDigest(cp)
	if err != nil {
		return Manifest{}, err
	}
	return Manifest{Entries: cp, Digest: digest}, nil
}

// Validate 重算总摘要并与声明值比对；摘要不匹配即 ErrDigestMismatch。
func (m Manifest) Validate() error {
	if len(m.Entries) == 0 {
		return ErrEmptyManifest
	}
	if err := validateEntries(m.Entries); err != nil {
		return err
	}
	if err := m.Digest.Validate(); err != nil {
		return errors.Wrap(err, "artifact: 清单总摘要")
	}
	expected, err := computeManifestDigest(m.Entries)
	if err != nil {
		return err
	}
	if !m.Digest.Equal(expected) {
		return errors.Wrap(ErrDigestMismatch, fmt.Sprintf(
			"artifact: 清单总摘要期望 %s，实际 %s", expected, m.Digest))
	}
	return nil
}

func validateEntries(entries []Entry) error {
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		if err := e.Validate(); err != nil {
			return err
		}
		if seen[e.Path] {
			return fmt.Errorf("artifact: 清单条目 %q 重复", e.Path)
		}
		seen[e.Path] = true
	}
	return nil
}

// canonicalEntry 规范化 JSON 的条目形状（字段序固定；不随 map 迭代变化）。
type canonicalEntry struct {
	Path      string `json:"path"`
	Algorithm string `json:"algorithm"`
	Value     string `json:"value"`
	Size      int64  `json:"size"`
	MIME      string `json:"mime"`
}

func computeManifestDigest(entries []Entry) (Digest, error) {
	sorted := append([]Entry(nil), entries...)
	slices.SortFunc(sorted, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	canonical := make([]canonicalEntry, 0, len(sorted))
	for _, e := range sorted {
		canonical = append(canonical, canonicalEntry{
			Path:      e.Path,
			Algorithm: e.Digest.Algorithm,
			Value:     e.Digest.Value,
			Size:      e.Size,
			MIME:      e.MIME,
		})
	}
	body, err := json.Marshal(canonical)
	if err != nil {
		return Digest{}, errors.Wrap(err, "artifact: 清单规范化失败")
	}
	return NewDigest(body), nil
}
