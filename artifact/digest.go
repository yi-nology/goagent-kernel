// Package artifact 工作区与产物的**完整性契约**（K-04，issue #580）。
//
// 生命周期: Experimental（v0.82.0 定级）——本包仍会改、删、拆，升级风险自负；
// 定级理由见 api-lifecycle.yaml。
//
// # 它回答什么
//
// 事件面早已宣告 `artifact_registered`，回执里也带着 `Artifacts []string`，
// 但「产物」此前只有字符串引用：没有身份、没有摘要、没有清单、没有血缘。
// 于是审批/重跑绑定的是路径，上游覆盖文件后引用就失效；「这个产物是谁、哪次
// 尝试、基于哪些输入产出的」无处可查；摘要比对口径各宿主各写一份。
//
// 本包只给**契约与判据**：
//
//   - `Digest` / `Ref`：产物不可变引用（ID + 内容摘要），内容不匹配即拒收；
//   - `WorkspaceRef` / `WorkspaceRevision`：工作区身份与不可变修订，旧修订拒收；
//   - `Manifest`：产物清单（条目 + 各自摘要 + 总摘要），总摘要由条目规范化计算；
//   - `Lineage`：生产者（执行 + 尝试）与输入引用，可从产物反查来源；
//   - `RegisteredEvent`：`artifact_registered` 的字段形状（含 digest 可选扩展）。
//
// # 边界（非目标）
//
//   - **不存内容**：不碰文件系统、对象存储、桶管理；存储 SPI 在 runtime 侧；
//   - **不定义业务 kind**：报告/日志/脚本等由宿主定义，本包原样携带；
//   - **不改 `worktree` / `backend` 的既有判据**：路径声明与挂载声明继续归它们；
//     本包只提供版本/摘要/血缘的引用面。
package artifact

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/oekit/pkg/encoding"
	"github.com/oekit/pkg/errors"
)

// AlgorithmSHA256 摘要算法标识（本包只提供一种；新增算法要显式扩展）。
const AlgorithmSHA256 = "sha256"

// Digest 内容摘要（算法 + 值）。
//
// 值必须是该算法的小写十六进制全长编码——大小写混写会让「同一份内容」
// 出现两个不同的引用，而引用的相等性正是完整性的判据。
type Digest struct {
	// Algorithm 算法标识（当前只允许 AlgorithmSHA256）。
	Algorithm string
	// Value 摘要值（sha256 = 64 位小写十六进制）。
	Value string
}

// NewDigest 计算内容摘要。
//
// 单源：oekit/pkg/encoding.Sha256Hex 与 sideeffect.HashPayload 是同一个实现
// （sha256 + 小写十六进制）。本包不另写一份——算法/编码口径一旦分叉，
// 「同一份内容」会在两个契约里得到两个身份。
func NewDigest(content []byte) Digest {
	return Digest{Algorithm: AlgorithmSHA256, Value: encoding.Sha256Hex(content)}
}

// Valid 摘要是否合法（算法在词表内、值是小写十六进制全长）。
func (d Digest) Valid() bool {
	if d.Algorithm != AlgorithmSHA256 {
		return false
	}
	if len(d.Value) != 64 || strings.ToLower(d.Value) != d.Value {
		return false
	}
	_, err := hex.DecodeString(d.Value)
	return err == nil
}

// Validate 判摘要是否合法；零值与越界值都拒。
func (d Digest) Validate() error {
	if strings.TrimSpace(d.Algorithm) == "" {
		return errors.New("artifact: 摘要缺算法标识")
	}
	if !d.Valid() {
		return fmt.Errorf("artifact: 摘要非法（算法 %q，值长度 %d；只接受 sha256 的 64 位小写十六进制）",
			d.Algorithm, len(d.Value))
	}
	return nil
}

// String 返回可持久化的规范形态 `sha256:<hex>`。
func (d Digest) String() string { return d.Algorithm + ":" + d.Value }

// Equal 两份摘要是否相同（算法与值都必须相同）。
func (d Digest) Equal(other Digest) bool {
	return d.Algorithm == other.Algorithm && d.Value == other.Value
}

// ParseDigest 解析 `sha256:<hex>` 形态；形态不对或值非法都报错。
func ParseDigest(s string) (Digest, error) {
	algorithm, value, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok {
		return Digest{}, fmt.Errorf("artifact: 摘要 %q 不是「算法:值」形态", s)
	}
	d := Digest{Algorithm: algorithm, Value: value}
	if err := d.Validate(); err != nil {
		return Digest{}, err
	}
	return d, nil
}
