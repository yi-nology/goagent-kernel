// token.go —— 权威铸造的凭据（授权令牌 / 转移提案标识与回执令牌）。
//
// 与 handoff / taskboard 同一条纪律：凭据由**判据面**铸造，调用方不自行
// 生成。铸造单源 oekit/pkg/stringx.RandomToken（#693——不再手写
// rand.Read + hex）。失败形态 **error**（与 taskboard.ErrMintToken 同向）：
// 可预测的令牌让「凭令牌认人」名存实亡，绝不降级；但本包是 Experimental，
// 调用链上已有 error 返回位，故走上抛而非 panic（panic 的成文裁决见
// sideeffect.MintHolder——Stable 导出面改签名属 BREAKING）。
package ownership

import (
	"github.com/oekit/pkg/errors"
	"github.com/oekit/pkg/stringx"
)

// ErrMintCredential 铸造凭据失败（底层随机源不可用——fail-fast，不降级为
// 可预测凭据）。与 taskboard.ErrMintToken / sideeffect.ErrMintHolder 同向。
var ErrMintCredential = errors.New("ownership: 铸造凭据失败")

// mintRandom 取 128 位随机数的十六进制形式（单源 stringx.RandomToken）。
func mintRandom() (string, error) {
	tok, err := stringx.RandomToken(16, stringx.TokenHex)
	if err != nil {
		return "", errors.Wrap(ErrMintCredential, err.Error())
	}
	return tok, nil
}

// mintToken 铸造授权令牌（128 位随机）。
func mintToken() (string, error) {
	raw, err := mintRandom()
	if err != nil {
		return "", err
	}
	return "own-" + raw, nil
}

// mintReceiptToken 铸造转移回执令牌（与授权令牌区分前缀，便于审计辨认）。
func mintReceiptToken() (string, error) {
	raw, err := mintRandom()
	if err != nil {
		return "", err
	}
	return "receipt-" + raw, nil
}

// mintTransferID 铸造转移提案标识（128 位随机）。
func mintTransferID() (TransferID, error) {
	raw, err := mintRandom()
	if err != nil {
		return "", err
	}
	return TransferID("xfer-" + raw), nil
}
