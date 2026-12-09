package eventbus

// Normalize 返回事件的**存储落库口径**归一（issue #653）：Level 缺省补
// "info"、Payload nil 归一为空对象。
//
// 存储适配器把事件写成行时，两处空值会造成口径分叉：Level 空串让消费方
// 各自补缺省（补的词还可能不一样）；Payload nil 与「空载荷」在 NOT NULL
// 列上是两种形态，往返一趟凭空引入 NULL 态。本函数把「落库前该长什么样」
// 单源到词表主人本包——下游 pgstore/sqliteadapter 两个参考实现此前各带
// 一份逐字相同的私有副本。
//
// 与发布路径的分工：Bus/DurablePublisher 的发布面另有各自的发布判据
// （入口深拷贝 Clone、输入侧 ID 清零、OccurredAt 零值补发布时钟，见
// durable.go）——那些是**发布路径**语义，不属存储落库口径，本函数不代管。
//
// 归一在副本上做：Payload nil → 空 map 只影响返回值，不改传入事件的 map。
func Normalize(e Event) Event {
	if e.Level == "" {
		e.Level = "info"
	}
	if e.Payload == nil {
		e.Payload = map[string]any{}
	}
	return e
}

// StepIDArg 把 Event.StepID（*uint64）转成 SQL 参数形态：nil → nil（NULL），
// 否则 int64（数据库驱动的整型绑定走有符号 64 位——pgx 与 database/sql
// 两个下游适配器此前各带一份同形私有副本，#653）。
func StepIDArg(p *uint64) any {
	if p == nil {
		return nil
	}
	return int64(*p)
}
