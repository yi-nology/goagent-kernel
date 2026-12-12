// fair.go —— 加权公平份额选择器：编排层薄封装。
//
// # 判定本体在上游（ADR-0009 后续动作条款，issue #664）
//
// 公平判据的**机制**（served_i/w_i 最欠者优先 + 字典序平局 + 确定性遍历序）
// 已收编到 github.com/oekit/concurrency/fairness（concurrency v0.50.0，
// concurrency#496）——上游收编判据后，编排侧**转门面**而不是并存第二份实现，
// 这是 ADR-0009 写明的后续动作。本文件只保留编排层的三件事：
//
//   - 编排哨兵 ErrInvalidConfig：errors.Is 判定面保持本包身份；
//   - 编排语义用例不回归（公平性/确定性基准 #634 的数字口径不变）；
//   - 本包类型 FairPicker 继续作为宿主接线面（worker.Config.Pick 等）。
package scheduling

import (
	"github.com/oekit/concurrency/fairness"
	"github.com/oekit/pkg/errors"
)

// FairPicker 加权公平选择器：Pick 返回当前最「欠份额」的参与者。
//
// 零值不可用（构造期拒绝空集与非正权重）；构造后**只读权重、只增计数**，
// 并发使用方自担同步（判据面不做内部锁——它通常被宿主的调度循环单线程消费；
// 要并发就把它包进自己的锁里，判据不隐藏同步成本）。
//
// 权重变更不走「改其中一条」：用新权重表重建一份 Picker（换整份纪律），
// 旧的 served 计数想保留就经 Served() 带进 NewFairPickerWithServed。
//
// 判定语义由上游 fairness 单源（served_i/w_i 最欠者优先、平局按键字典序、
// 全程不依赖 map 遍历顺序与时钟）。
type FairPicker struct {
	p *fairness.Picker
}

// NewFairPicker 按权重表构造选择器。权重必须全为正；空集拒绝。
//
// 权重为 0 或负的参与者会让「应得份额」失去意义（0 权重者永远不该被选，
// 负权重无从解释）——装配期就拒，不静默钳位。
func NewFairPicker(weights map[string]int) (*FairPicker, error) {
	return NewFairPickerWithServed(weights, nil)
}

// NewFairPickerWithServed 在 NewFairPicker 的基础上带入既有服务计数
// （权重变更换整份时保留历史公平性）。
//
// served 里的未知键忽略（参与者已撤出），已登记但缺计数的按 0 起。
func NewFairPickerWithServed(weights map[string]int, served map[string]uint64) (*FairPicker, error) {
	p, err := fairness.NewPickerWithServed(weights, served)
	if err != nil {
		// 哨兵身份保本包承诺（errors.Is(err, ErrInvalidConfig) 不变），
		// 上游文案（点名违规键值）作为上下文并入。
		return nil, errors.Wrap(ErrInvalidConfig, "scheduling: 公平选择器权重表非法（"+err.Error()+"）")
	}
	return &FairPicker{p: p}, nil
}

// Pick 返回当前最欠份额的参与者（不推进计数——是否算一次服务由调用方
// Record 决定，选中后不消费是合法的：调用方可能对它探活后再放弃）。
//
// 口径（上游单源）：served_i / weight_i 最小者（每权重份欠得最多）；平局按名字字典序。
func (p *FairPicker) Pick() string { return p.p.Pick() }

// Record 记一次对 key 的服务（推进它的已服务计数）。
//
// 未登记的 key 忽略——选择器的参与者集在构造期定死，运行期不收新成员
// （要扩员就重建一份，与「换整份」同一条纪律）。
func (p *FairPicker) Record(key string) { p.p.Record(key) }

// Served 返回一份服务计数的快照（权重变更换整份时带走历史）。
func (p *FairPicker) Served() map[string]uint64 { return p.p.Served() }

// MaxDebt 公平性的观察量（诊断面，不参与判定）：应得比例的最大落差
// max_i(served_i/w_i) − min_i(served_i/w_i)。0 = 完全成比例；
// 越大说明有人按权重份算落后得越多。命名直说它是债的幅度：
// 宿主拿它做告警阈值时，刻度是「每权重份的服务次数差」。
func (p *FairPicker) MaxDebt() float64 { return p.p.MaxDebt() }
