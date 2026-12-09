// Package racejudge —— 「恰好一个赢家」类并发判据的**共享骨架**（issue #666）。
//
// 生命周期: Experimental（v0.94.0 定级）——internal 内部件，Go 可见性规则已挡住
// 外部引用，无对外兼容承诺；定级理由见 api-lifecycle.yaml，分级规则见
// docs/api-compat.md。
//
// # 它收的是什么
//
// 四处判据（`taskboard.ConcurrentClaim` / `taskboard.DuplicateTokenSubmit` /
// `coord.ConcurrentTxn` / `handoff.ConcurrentTake`）是**同一并发判据的四份近似拷贝**：
// 起跑闸 + WaitGroup + 计数 + 「赢家 / 正常输家 / 没走到争用 / 基础设施故障」四分类
// 加上「故障不算输家」这条硬纪律（把存储故障算成输家，判据会在存储坏掉时变绿）。
// 各处真正不同的只有两样：**词表**（什么错误算输家、什么算没走到争用）与
// **收尾判据**（赢家数必须恰好 1、版本必须恰好 +1、超时怎么报）。
//
// ⇒ 骨架收进本包，各处只留词表适配与收尾判据。形状演化从此只有一份真相。
//
// # 为什么收在 internal 而不是收在某个公共包
//
// 四处判据分属四个公共包（taskboard / coord / handoff），谁都不是对方的
// 上游 ⇒ 把共享骨架放进任何一个公共包都会造出「A 依赖 B」的依赖方向债
// （而本仓的依赖方向是门禁判的，不是靠自觉）。internal 包是唯一不产生对外
// 承诺的位置：Go 可见性规则挡住外部引用，宿主既不可 import 也不用升级 ⇒
// 骨架形态演进不留破坏面。
//
// # 纪律不许在共享层放宽
//
// 本包只做**分类计数**，不替调用方决定分类（各包的错误哨兵不同，词表归各包）。
// 但「基础设施故障必须能被单独指出」这条纪律由本包兜底：故障进 `Result.FatalErr`
// 并**原样**返回（包装文案由调用方给——各包的措辞不同），绝不混进输家计数。
package racejudge

import (
	"sync"
	"time"

	"github.com/oekit/concurrency/async"
	"github.com/oekit/pkg/errors"
)

// Class 是一次竞速尝试的分类。
type Class int

const (
	// Winner 赢家：本次尝试达成了争用的目标。
	Winner Class = iota
	// Loser 正常输家：争用真的发生了，只是没赢（不是「没测到」）。
	Loser
	// NotReached 没走到争用那一步：判定无效，**不等于「输」**。
	NotReached
	// Fatal 基础设施故障：判据给不出结论。
	Fatal
)

// Result 一次竞速的计数结论。
//
// 契约违反（赢家数不等于 1 之类）的收尾判据归调用方：本包只负责把
// 「谁赢了、谁输了、谁没走到争用、是不是出了故障」数清楚。
type Result struct {
	// Winners 赢家数（各判据的契约要求恰好 1）。
	Winners int
	// Losers 正常输家数。
	Losers int
	// NotReached 没走到争用这一步的尝试数。
	NotReached int
	// NotReachedIdx 没走到争用这一步的尝试下标（供调用方点名是谁）。
	NotReachedIdx []int
	// FatalErr 首个基础设施故障（nil 表示没有）。
	FatalErr error
}

// Runner 是参与竞速的一次尝试：返回 nil 表示成功，非 nil 是失败原因
// （由 `Classify` 归类）。下标 i 是本次尝试的参与者序号。
//
// @seam: no-reentry no-blocking panic-caller
// 约束三条：① **不得重入**——回调在**取计数锁之前**调用（分类计数在回调之后才
// 加锁）⇒ 回调里再调本包不会死锁；② **不得阻塞**——它跑在起跑闸上，一个阻塞的
// 回调会把整场竞速拖住；③ **panic 隔离**——回调跑在 async.GoSafeLabeled 协程里，
// panic 不会掀翻判据（但那次尝试**不计入任何分类**）。
type Runner func(i int) error

// Classify 把第 i 次尝试的结果归类。err 为 nil 时是成功尝试。
//
// 词表归调用方所有：各包的错误哨兵不同（「输」在本包可能是 ErrTaken /
// ErrLeaseLost / applied=false，「没走到争用」又各不相同）。
// @seam: no-reentry no-blocking panic-caller
// 约束同 `Runner`：**不得重入**（在取计数锁之前调用）/ **不得阻塞** / **panic 隔离**。
type Classify func(i int, err error) Class

// ErrTimeout 判据收口超时——被测实现可能挂死。
var ErrTimeout = errors.New("racejudge: 判据收口超时——被测实现可能挂死")

// Run 让 n 个竞争者**同时**起跑（起跑闸），收拢四分类计数。
//
// timeout <= 0 表示不设收口时限（调用方自己保证不会挂死）。
//
// 返回的 error 只有两个来源：
//
//   - 基础设施故障：`Result.FatalErr` 的**原值**（未包装——包装文案由调用方给，
//     各包的措辞不同）；
//   - 收口超时：`ErrTimeout`。
//
// 无论哪种失败，`Result.Winners` 仍带已数到的赢家数（调用方要报「赢家 1 个
// 但另有故障」这类结论）。
func Run(n int, label string, timeout time.Duration, classify Classify, run Runner) (Result, error) {
	if n < 1 {
		return Result{}, errors.New("racejudge: 判据需要至少一个竞争者")
	}
	var (
		mu    sync.Mutex
		res   Result
		start = make(chan struct{})
		wg    sync.WaitGroup
	)
	for i := range n {
		wg.Add(1)
		// 走 async.GoSafeLabeled 而非裸 go func：本仓门禁禁止裸 goroutine
		//（panic 无法被外层 recover 捕获，会直接杀掉宿主进程）。
		async.GoSafeLabeled(label, func() {
			defer wg.Done()
			<-start
			err := run(i)
			cls := classify(i, err)
			mu.Lock()
			defer mu.Unlock()
			switch cls {
			case Winner:
				res.Winners++
			case Loser:
				res.Losers++
			case NotReached:
				res.NotReached++
				res.NotReachedIdx = append(res.NotReachedIdx, i)
			case Fatal:
				if res.FatalErr == nil {
					res.FatalErr = err
				}
			}
		})
	}
	close(start)
	if timeout <= 0 {
		wg.Wait()
		return res, res.FatalErr
	}
	done := make(chan struct{})
	// 收口时限：判据自己也不能挂死（同一纪律）。
	async.GoSafeLabeled(label+".wait", func() {
		defer close(done)
		wg.Wait()
	})
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return res, res.FatalErr
	case <-timer.C:
		return res, ErrTimeout
	}
}
