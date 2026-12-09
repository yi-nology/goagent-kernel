package taskboard

import (
	"github.com/oekit/pkg/errors"
	"github.com/oekit/pkg/stringx"
)

// ErrMintToken 铸造租约令牌失败（底层随机源不可用——fail-fast，不降级为
// 可预测令牌：令牌跨进程不复用不重合是 ABA 封死的前提）。
var ErrMintToken = errors.New("taskboard: 铸造租约令牌失败")

// MintLeaseToken 铸一枚 `tok-` 前缀的租约令牌（16 字节 hex 随机，#655）。
//
// 任务板的认领/续租/收场全部**凭 token 不凭内容**——令牌的形态约定
// （前缀 + 16 字节随机 hex）是本包契约的一部分，铸造单源到词表主人本包：
// 下游参考存储适配器此前各带一份逐字相同的私有 mintToken，各拼一次
// `stringx.RandomToken(16, TokenHex) + "tok-"`，拼错前缀/长度会静默破坏
// 「跨进程不复用不重合 ⇒ ABA 封死」的判据。
func MintLeaseToken() (string, error) {
	tok, err := stringx.RandomToken(16, stringx.TokenHex)
	if err != nil {
		return "", errors.Wrap(ErrMintToken, err.Error())
	}
	return "tok-" + tok, nil
}
