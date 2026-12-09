// contention.go —— 领取的并发正确性**判据**（判据，不是测试风格）。
//
// 与 taskboard.ConcurrentClaim 同一形态：让 N 个接收方在同一个起跑线上
// 同时 Take 同一单，赢家必须恰好 1 个。判据长在包里，宿主的存储实现
// 被它跑一遍就算验过契约。
// # 骨架与词表（issue #666）
//
// 起跑闸 + 四分类计数 + 收口时限收在 @@internal/racejudge@@——本包的
// ConcurrentTake 与 taskboard / coord 的同形判据共用它。本包只留**词表**
// （本包哨兵怎么归类：ErrTaken 是输家、ErrExpired / ErrNotAddressee /
// ErrAlreadySettled 是「没走到争用」）与**收尾判据**（赢家恰好 1 + 超时措辞 +
// 点名没走到争用的接收方）。
package handoff

import (
	"context"
	"time"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/internal/racejudge"
)

// ConcurrentTake 让多个接收方同时领取同一交接单，返回成功者数量。
//
// 判定（与 taskboard.ConcurrentClaim 同源）：
//
//   - 成功者必须**恰好 1 个**（0 = 谁都领不了；>1 = 存储没做到原子转移）；
//   - 输家的错误必须是 ErrTaken（不能是 ErrExpired / ErrNotAddressee 之类
//     ——那说明这些领取者压根没走到争用那一步，这次判定没测到想测的东西）；
//   - 任何**其它**错误都是基础设施故障，显式报出——把「数据库连不上」算成
//     输家，判据会在存储坏掉时变绿（测到的是「没人赢」而不是「只有一个
//     赢家」）。
//
// ttl 用于给判定留一个整体时限（避免存储实现挂死拖垮调用方）。
func ConcurrentTake(ctx context.Context, s Store, key Key, tos []Agent, ttl time.Duration) (int, error) {
	if len(tos) == 0 {
		return 0, errors.New("handoff: 并发领取判据需要至少一个接收方")
	}
	if ttl <= 0 {
		return 0, errors.New("handoff: 并发领取判据需要正的整体时限")
	}
	// 骨架（起跑闸 + 四分类计数 + 收口时限）走 internal/racejudge（issue #666）：
	// 本函数只留 **词表**（本包的错误哨兵怎么归类）与收尾判据。
	res, err := racejudge.Run(len(tos), "handoff.contention.take", ttl,
		func(_ int, err error) racejudge.Class {
			switch {
			case err == nil:
				return racejudge.Winner
			case errors.Is(err, ErrTaken):
				// 正常的输家：争用真的发生了。
				return racejudge.Loser
			case errors.Is(err, ErrExpired), errors.Is(err, ErrNotAddressee), errors.Is(err, ErrAlreadySettled):
				// 没走到争用那一步：这次判定没测到想测的东西。
				return racejudge.NotReached
			default:
				return racejudge.Fatal
			}
		},
		func(i int) error {
			_, err := s.Take(ctx, key, tos[i])
			return err
		})
	if err != nil {
		if errors.Is(err, racejudge.ErrTimeout) {
			return 0, errors.New("handoff: 并发领取判据超时——存储实现可能挂死")
		}
		return 0, errors.Wrap(err, "handoff: 并发领取判据遭遇基础设施故障")
	}
	if res.NotReached > 0 {
		wrong := make([]Agent, 0, len(res.NotReachedIdx))
		for _, i := range res.NotReachedIdx {
			wrong = append(wrong, tos[i])
		}
		return 0, errors.New("handoff: 有接收方因 " + joinAgents(wrong) + " 未走到争用（判定无效）")
	}
	if res.Winners != 1 {
		return res.Winners, errors.New("handoff: 并发领取赢家数量违反契约（应为 1）")
	}
	return res.Winners, nil
}
