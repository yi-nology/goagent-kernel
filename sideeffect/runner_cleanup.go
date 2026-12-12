// runner_cleanup.go —— 失败收尾：撤销执行意图 + 放闸。
//
// 收尾的共同纪律（issue #727）：**清理失败必须变红**。清理失败后执行意图
// 悬置 ⇒ 这个 Key 要么被卡住（租约未过期 ⇒ 无辜重试被顶回），要么被误转
// 未知态（要求人工对账，而这次什么都没施加）——调用方看不见任何信号，
// 就没法告警/补偿。此前 Runner 的三条清理出口把错误用 `_ =` 吞掉，与同
// 文件里 MarkUncertain 失败「必须变红」的口径自相矛盾（一条清理出口变绿、
// 一条变红）。
package sideeffect

import (
	"context"

	"github.com/oekit/pkg/errors"
)

// abandonIntent 撤销本次尝试的执行意图 + 放闸，并把**清理失败并进错误链**。
//
// 返回值语义：
//   - 清理成功 ⇒ 原样返回 cause（cause 为 nil 时返回 nil）；
//   - 清理失败 ⇒ 返回「cause + 清理错误」的合成错误链（cause 为 nil 时只
//     返回清理错误）——调用方 errors.Is 两边都判得到，原始错误身份不变。
//
// reason 是撤销理由（落进错误消息，让调用方知道是哪一段收尾失败）。
func abandonIntent(store Store, ctx context.Context, act Action, lease Lease, reason string, cause error) error {
	cleanupErr := store.Abandon(ctx, act, lease, reason)
	if cleanupErr == nil {
		return cause
	}
	wrapped := errors.Wrap(cleanupErr,
		"失败收尾未成功（"+reason+"）：撤销执行意图 + 放闸失败 ⇒ 执行意图可能仍悬置",
		"key", string(act.Key))
	if cause == nil {
		return wrapped
	}
	return errors.Append(cause, wrapped)
}
