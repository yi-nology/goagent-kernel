// identity.go —— 动作身份 / 持有者身份的铸造原语（从 sideeffect.go 拆出，
// 只为守住「单文件 400 行」的结构阈值；判据归属不变）。
package sideeffect

import (
	"fmt"

	"github.com/oekit/pkg/encoding"
	"github.com/oekit/pkg/errors"
	"github.com/oekit/pkg/stringx"
)

// HashPayload 动作 Payload 的身份摘要（sha256 hex，v0.33.0 后新增）。
//
// 存储实现用它把「同 Key 必须同 Payload」落成可持久化、可比对的定长值
// （Action 身份三元组之一，见 ErrActionConflict）。统一在本包给出：
// 两个参考实现与宿主各自实现哈希算法的话，比对口径会漂——而身份比对
// 恰恰是「同一份事实」的判据，判据本身不能有两份。
//
// nil 与空切片同值（都哈希为空输入）——Payload 缺省即空，不制造
// 「没传」与「传了空」的身份分裂。
func HashPayload(p []byte) string {
	// 单源：oekit/pkg/encoding.Sha256Hex 就是 sha256.Sum256 + hex.EncodeToString
	// （小写十六进制、全长）。本仓不另写一份——哈希算法与编码口径一旦分叉，
	// 「同 Key 同 Payload」的比对会得出两个不同答案（coord 的持久化身份、
	// pgstore 的身份列、sidetest 的替身都读这一个入口）。
	return encoding.Sha256Hex(p)
}

// ErrMintHolder 铸造持有者身份失败（底层随机源不可用）。
//
// fail-fast，不降级为可预测凭据：可预测的持有者身份让「凭持有者认人」
// 名存实亡（与 taskboard.ErrMintToken 同向的裁决）。
var ErrMintHolder = errors.New("sideeffect: 铸造持有者身份失败")

// credBytes 凭据随机字节数（128 位）——凭据铸造的**长度口径单源**
// （issue #693：四份逐字同形的随机凭据拷贝收成一处）。
const credBytes = 16

// TryMintHolder 铸造一份持有者身份（**可判定失败**的形态，issue #693）。
//
// 返回 error ⇒ 随机源不可用；绝不降级为可预测凭据。
//
// 为什么给它一个 error 出口：宿主想把「铸造失败」接线成「可观测、可重试」
// 时，需要一个**可判定的错误值**——panic 不是错误值（它掀翻调用方，且
// 无法按 errors.Is 分流）。旧入口 [MintHolder] 只有 panic 形态，那条路径
// 上拿不到任何可判错误。
func TryMintHolder() (string, error) {
	tok, err := stringx.RandomToken(credBytes, stringx.TokenHex)
	if err != nil {
		return "", errors.Wrap(ErrMintHolder, "随机源不可用", "cause", err.Error())
	}
	return tok, nil
}

// MintHolder 铸造一份持有者身份（Lease.Holder / Reconcile.Holder 的参考
// 铸造原语，v0.33.0）。
//
// 128 位随机数，不可预测、授予之间不重合。存储实现**可以**用它，也可以用
// 任何不可预测的方案（存储侧序列派生、UUIDv4 等），但铸造必须发生在
// **存储侧的授予动作里**——调用方自选的身份等于没有身份（与 taskboard
// 「令牌由存储铸造」同一条纪律：凭据由判据面铸造）。随机源失败时直接
// panic：宁可拒绝授予，也不发一份可预测的凭据。
//
// 铸造原语已收成**上游单源**（oekit/pkg/stringx.RandomToken，issue #693：
// 本仓曾有四份逐字同形的 rand.Read+hex 拷贝）——本函数只做前缀/长度口径
// 与失败裁决（panic）。
//
// # 想要可判错误的宿主用 [TryMintHolder]
//
// 本函数是 panic 形态（既有行为逐字不变）；需要 error 形态的接线走
// TryMintHolder。
func MintHolder() string {
	v, err := TryMintHolder()
	if err != nil {
		// panic 文案沿用旧形态（「铸造持有者身份失败: <根因>」）：既有日志
		// 匹配与人工判读口径逐字不变。
		panic(fmt.Sprintf("铸造持有者身份失败: %v", errors.Cause(err)))
	}
	return v
}
