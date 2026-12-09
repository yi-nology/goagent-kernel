// judge_test.go —— 共享骨架的行为钉住（数据一律合成，不碰真实存储）。
//
// # 这层为什么值得单独写用例
//
// 骨架一旦被四处判据共用，它的一个分类错误会同时污染四个包的契约判定
// （最坏形态：把基础设施故障算成输家 ⇒ 四处判据在存储坏掉时一起变绿）。
// 故四类计数、超时收口、故障原样返回、panic 隔离逐条钉死。
package racejudge

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/oekit/pkg/errors"
)

// TestRunCountsFourClasses 四类计数与 NotReached 下标点名。
func TestRunCountsFourClasses(t *testing.T) {
	boom := errors.New("boom")
	res, err := Run(4, "test.race", 0,
		func(i int, err error) Class {
			switch i {
			case 0:
				return Winner
			case 1:
				return Loser
			case 2:
				return NotReached
			default:
				return Fatal
			}
		},
		func(i int) error {
			if i == 3 {
				return boom
			}
			return nil
		})
	if !errors.Is(err, boom) {
		t.Fatalf("故障必须原样返回（调用方自己包装）：got %v", err)
	}
	if res.Winners != 1 || res.Losers != 1 || res.NotReached != 1 {
		t.Fatalf("四类计数不对：%+v", res)
	}
	if len(res.NotReachedIdx) != 1 || res.NotReachedIdx[0] != 2 {
		t.Fatalf("NotReached 下标点名不对：%+v", res.NotReachedIdx)
	}
	if !errors.Is(res.FatalErr, boom) {
		t.Fatalf("FatalErr 必须是首个故障原值：%v", res.FatalErr)
	}
}

// TestRunFatalKeepsWinnerCount 出了故障时已数到的赢家数仍要带出去
// （调用方要报「赢家 1 个但另有故障」）。
func TestRunFatalKeepsWinnerCount(t *testing.T) {
	boom := errors.New("boom")
	res, err := Run(2, "test.race", 0,
		func(i int, err error) Class {
			if err != nil {
				return Fatal
			}
			return Winner
		},
		func(i int) error {
			if i == 1 {
				return boom
			}
			return nil
		})
	if !errors.Is(err, boom) {
		t.Fatalf("故障必须原样返回：%v", err)
	}
	if res.Winners != 1 {
		t.Fatalf("故障时赢家数仍要带出去：%+v", res)
	}
}

// TestRunTimeout 收口时限：被测实现挂死时判据自己不能挂死。
func TestRunTimeout(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	res, err := Run(2, "test.race", 50*time.Millisecond,
		func(i int, err error) Class { return Loser },
		func(i int) error {
			<-block
			return nil
		})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("收口超时必须报 ErrTimeout：%v", err)
	}
	if res.Winners != 0 {
		t.Fatalf("超时不应有赢家：%+v", res)
	}
}

// TestRunRejectsEmpty 零个竞争者是装配期错误，不是「零赢家」。
func TestRunRejectsEmpty(t *testing.T) {
	_, err := Run(0, "test.race", 0,
		func(i int, err error) Class { return Winner },
		func(i int) error { return nil })
	if err == nil {
		t.Fatal("零竞争者必须报错")
	}
}

// TestRunIsolatesPanic 竞争者 panic 不得掀翻判据（async.GoSafe 隔离），
// 也不得让判据收不到口。
func TestRunIsolatesPanic(t *testing.T) {
	var ran atomic.Int64
	res, err := Run(2, "test.race", 0,
		func(i int, err error) Class {
			if err != nil {
				return Fatal
			}
			return Winner
		},
		func(i int) error {
			if i == 0 {
				panic("boom")
			}
			ran.Add(1)
			return nil
		})
	if err != nil {
		t.Fatalf("panic 被隔离后不应产生故障结论：%v", err)
	}
	if ran.Load() != 1 || res.Winners != 1 {
		t.Fatalf("panic 的那一次不该计入赢家：ran=%d res=%+v", ran.Load(), res)
	}
}
