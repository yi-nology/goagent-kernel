// priority.go —— 优先级排序：编排层薄封装。
//
// # 判定本体在上游（ADR-0009 后续动作条款，issue #664）
//
// 排序判据的**机制**（(优先级降序, key 升序) + 稳定排序 + 输入重排不影响结果）
// 已收编到 github.com/oekit/pkg/slicex（pkg v0.82.0 的 Order/TopK，pkg#784）
// ——排序是纯机械判据，编排侧转薄封装而不并存第二份实现。
// 本文件保留编排层的类型安全：具名类型 Priority（数值越大越优先、零值最低档）
// 在边界上转换成上游的 int 口径——编排层读得出语义，机制面只认数字。
package scheduling

import "github.com/oekit/pkg/slicex"

// Priority 优先级：数值越大越优先。
//
// 只定义相对次序，不定义刻度含义（「多少算高」是宿主的策略）。
// 缺省零值即最低档——未声明优先级的请求排在所有声明过的后面，
// 方向取「漏声明的拿到最弱的那档」，与 sandbox.Level 同一条口径。
type Priority int

// Order 把 items 按 (优先级降序, key 升序) 排出确定性次序，返回新切片
// （不改输入——排序是判据，不是对调用方数据的原地改写）。
//
// keyFunc 必须给出稳定的标识（同优先级内的平局裁决依据）。两个条目
// key 相同则次序由稳定排序保留输入次序——但那是宿主的错误（同一 key
// 两次出现，标识已经不唯一），本函数不替它纠偏。
//
// prioFunc 为 nil 视为全部 Priority(0)——只有一组时次序由 key 决定。
func Order[T any](items []T, keyFunc func(T) string, prioFunc func(T) Priority) []T {
	if prioFunc == nil {
		return slicex.Order(items, keyFunc, nil)
	}
	return slicex.Order(items, keyFunc, func(it T) int { return int(prioFunc(it)) })
}

// TopK 从 items 里按 Order 的同一口径取前 n 个（确定性）。
//
// n<=0 返回空——「要 0 个」是合法请求，不是错误；负值同样按 0 处理
// （调用方算错了配额，不该由排序判据替它 panic）。
func TopK[T any](items []T, keyFunc func(T) string, prioFunc func(T) Priority, n int) []T {
	if n <= 0 {
		return nil
	}
	ordered := Order(items, keyFunc, prioFunc)
	return ordered[:min(n, len(ordered))]
}
