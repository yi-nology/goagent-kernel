package artifact

import (
	"fmt"
	"strings"

	"github.com/oekit/pkg/errors"
)

// RegisteredEvent `artifact_registered` 事件的字段形状。
//
// 字段与 kernel eventbus 的既有 payload 约定对齐（artifact_id / kind / title /
// seq / mime / size）；`digest` 是**加法**扩展（旧消费方忽略未知字段即可）。
// 本类型只定义载荷形状，事件发布仍走 eventbus（本包不 import eventbus）。
type RegisteredEvent struct {
	// ArtifactID 产物身份（与 Ref.ID 对齐）。
	ArtifactID string `json:"artifact_id"`
	// Digest 内容摘要（`sha256:<hex>`；可空以兼容旧生产者）。
	Digest string `json:"digest,omitempty"`
	// Kind 产物种类（宿主词形）。
	Kind string `json:"kind,omitempty"`
	// Title 人读标题。
	Title string `json:"title,omitempty"`
	// Seq 时间线序号（>=0）。
	Seq int64 `json:"seq,omitempty"`
	// MIME 媒体类型。
	MIME string `json:"mime,omitempty"`
	// Size 字节数（>=0）。
	Size int64 `json:"size,omitempty"`
}

// NewRegisteredEvent 用产物引用构造事件载荷（ID 与摘要一致）。
func NewRegisteredEvent(ref Ref, kind, title string, seq int64, mime string, size int64) (RegisteredEvent, error) {
	if err := ref.Validate(); err != nil {
		return RegisteredEvent{}, err
	}
	e := RegisteredEvent{
		ArtifactID: ref.ID,
		Digest:     ref.Digest.String(),
		Kind:       kind,
		Title:      title,
		Seq:        seq,
		MIME:       mime,
		Size:       size,
	}
	if err := e.Validate(); err != nil {
		return RegisteredEvent{}, err
	}
	return e, nil
}

// Validate 判事件载荷是否自洽。
func (e RegisteredEvent) Validate() error {
	if strings.TrimSpace(e.ArtifactID) == "" {
		return errors.New("artifact: 产物事件缺 artifact_id")
	}
	if e.Seq < 0 {
		return fmt.Errorf("artifact: 产物事件序号为负（%d）", e.Seq)
	}
	if e.Size < 0 {
		return fmt.Errorf("artifact: 产物事件大小为负（%d）", e.Size)
	}
	if strings.TrimSpace(e.Digest) != "" {
		if _, err := ParseDigest(e.Digest); err != nil {
			return errors.Wrap(err, "artifact: 产物事件摘要")
		}
	}
	return nil
}

// Payload 返回可直接放入 eventbus payload 的 map。
//
// 六个既有键始终存在（值与既有约定一致）；`digest` 只在非空时附加——
// 旧消费者读不到新键也不受影响，新消费者可用它做完整性校验。
func (e RegisteredEvent) Payload() map[string]any {
	out := map[string]any{
		"artifact_id": e.ArtifactID,
		"kind":        e.Kind,
		"title":       e.Title,
		"seq":         e.Seq,
		"mime":        e.MIME,
		"size":        e.Size,
	}
	if e.Digest != "" {
		out["digest"] = e.Digest
	}
	return out
}
