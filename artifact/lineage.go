package artifact

import (
	"fmt"
	"strings"

	"github.com/oekit/pkg/errors"
)

// Producer 产物的生产者身份：一次执行 + 一次尝试。
//
// 形状与 delegate.ExecutionID / delegate.AttemptID 一致（string + uint64），
// 但本包**不 import delegate**：产物契约是更底层的引用面，反向依赖委托契约
// 会在 delegate 将来引用 ArtifactRef 时成环。K-01（StepRun/Attempt 身份）
// 落地后由它统一铸造，本类型保持同形可转换。
type Producer struct {
	// ExecutionID 一次执行（跨尝试稳定）。
	ExecutionID string
	// AttemptID 一次尝试（单调递增；重试/接管即换代）。
	AttemptID uint64
}

// Validate 判生产者身份是否自洽。
func (p Producer) Validate() error {
	if strings.TrimSpace(p.ExecutionID) == "" {
		return errors.New("artifact: 产物生产者缺 ExecutionID")
	}
	if p.AttemptID == 0 {
		return errors.New("artifact: 产物生产者缺 AttemptID（0 不是一次真实尝试）")
	}
	return nil
}

// Lineage 产物血缘：产物引用 + 生产者 + 输入引用集。
//
// 它回答「这个产物由谁、哪次尝试、基于哪些输入产出」。上游输入被替换后，
// 可从输入摘要判断下游是否陈旧；从产物可反查来源。
type Lineage struct {
	// Artifact 被描述的产物引用。
	Artifact Ref
	// Producer 生产者身份。
	Producer Producer
	// Inputs 输入产物引用（可为空——根产物没有输入）。
	Inputs []Ref
}

// Validate 判血缘是否自洽。
//
// 输入引用必须各自合法且不重复（同一输入被列两次会让「输入集」的语义
// 依赖书写次数）；重复即报错，不静默去重。
func (l Lineage) Validate() error {
	if err := l.Artifact.Validate(); err != nil {
		return errors.Wrap(err, "artifact: 血缘产物")
	}
	if err := l.Producer.Validate(); err != nil {
		return err
	}
	seen := make(map[string]bool, len(l.Inputs))
	for _, in := range l.Inputs {
		if err := in.Validate(); err != nil {
			return errors.Wrap(err, "artifact: 血缘输入")
		}
		key := in.ID + "@" + in.Digest.String()
		if seen[key] {
			return fmt.Errorf("artifact: 血缘输入 %s 重复", in.ID)
		}
		seen[key] = true
	}
	return nil
}

// InputIDs 返回输入产物的 ID 集（按输入顺序；供展示/索引，不参与身份）。
func (l Lineage) InputIDs() []string {
	out := make([]string, 0, len(l.Inputs))
	for _, in := range l.Inputs {
		out = append(out, in.ID)
	}
	return out
}
