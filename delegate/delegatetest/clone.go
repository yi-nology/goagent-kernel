package delegatetest

import "github.com/yi-nology/goagent-kernel/delegate"

// cloneResult 复制一份结果（切片与用量指针都要深拷）。
//
// 套件把结果交给实现后仍可能持有它；实现若原地改，套件的断言会看到
// 被改过的值——两条路径共用一份可变结果是最难查的串扰。
func cloneResult(res delegate.Result) delegate.Result {
	if res.Missing != nil {
		res.Missing = append([]string(nil), res.Missing...)
	}
	if res.Artifacts != nil {
		res.Artifacts = append([]string(nil), res.Artifacts...)
	}
	if res.Usage != nil {
		u := *res.Usage
		res.Usage = &u
	}
	return res
}
