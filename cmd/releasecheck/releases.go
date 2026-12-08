// releases.go —— git tag ↔ GitHub Releases 对账数据源适配层（issue #603）。
//
// 与 cmd/ledgercheck/issuestate.go 同一纪律：判据本体（missingReleases）是纯函数，
// 数据源走 `gh release list` + procx.ChildEnv 显式白名单；查不到 / 返回空集时
// 返回错误（调用方 exit 2），绝不静默当成「没有缺口」。
package main

import (
	"encoding/json"
	"fmt"
	"os/exec"

	"github.com/oagentkit/runtime/procx"
)

type ghRelease struct {
	TagName string `json:"tagName"`
}

// fetchReleases 拉取本仓全部 GitHub Releases 的 tagName 集合。
func fetchReleases() (map[string]bool, error) {
	cmd := exec.Command("gh", "release", "list",
		"--limit", "1000",
		"--json", "tagName")
	cmd.Env = procx.ChildEnv([]string{"GH_TOKEN", "GITHUB_TOKEN"})
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf(
				"拉取 GitHub Releases 失败（gh stderr=%s）——门禁给不出结论时必须报错，不得静默放行: %w",
				string(ee.Stderr), err)
		}
		return nil, fmt.Errorf(
			"拉取 GitHub Releases 失败（gh 不可用）——门禁给不出结论时必须报错，不得静默放行: %w", err)
	}
	var list []ghRelease
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("gh release list 输出不是合法 JSON: %w", err)
	}
	rels := make(map[string]bool, len(list))
	for _, r := range list {
		if r.TagName != "" {
			rels[r.TagName] = true
		}
	}
	if len(rels) == 0 {
		return nil, fmt.Errorf("gh release list 返回 0 条记录——空结果与「查不到」不可分，按给不出结论处理")
	}
	return rels, nil
}
