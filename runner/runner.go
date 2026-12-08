// Package runner —— 执行体的**能力声明与确定性匹配契约**（K-05 / issue #581）。
//
// 生命周期: Experimental（v0.83.0 定级）——本包仍会改、删、拆；定级理由见
// api-lifecycle.yaml。
//
// # 它回答什么
//
// 远程执行的能力信息此前分散在四处：`delegate` 的 `Capability` 集合回答
// 「谁能接这个委托」，`backend.Isolation` 回答「隔离够不够」，`scheduling`
// 回答「配额还有没有」，`artifact.WorkspaceRef` 回答「工作区在哪」。调度方要
// 一次匹配「能力 + 隔离 + 资源 + 网络区域 + 工作区亲和 + 控制指令支持面」，
// 只能把四套词表手工拼起来，且没有确定性判据——拼错一位就是「排到了不能跑
// 的执行体」，而下发之后才发现。
//
// 本包把这些条件收成**一份声明**与**一条匹配判据**：
//
//   - `Descriptor`：执行体声明自己有什么（能力词表复用 `delegate.Capability`，
//     隔离档复用 `backend.Isolation`，指令支持面复用 `controlplane.CommandSupport`，
//     工作区亲和复用 `artifact.WorkspaceRef`）——不新立第三套词表；
//   - `Requirements`：本次执行至少要多强；
//   - `Match`：纯函数，四种不匹配原因**全部可判**（缺能力 / 隔离不足 /
//     配额不足 / 亲和冲突），不允许「尽力而为」；
//   - `Select`：多候选择一，选择序列**确定**（最弱够用隔离 → 资源余量 →
//     标识字典序），不依赖候选列表的书写顺序。
//
// # 边界（非目标）
//
//   - 不建调度中心、队列、消息中间件；选择只是纯函数，执行权转移仍走
//     `ownership` 的两阶段转移与 `Fence`；
//   - 不定义业务能力词表（`delegate.Capability` 是开放字符串，宿主自定）；
//   - 不做配额记账（`scheduling.QuotaStore` 负责；本包只接收**可用量快照**）。
package runner

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/artifact"
	"github.com/yi-nology/goagent-kernel/backend"
	"github.com/yi-nology/goagent-kernel/controlplane"
	"github.com/yi-nology/goagent-kernel/delegate"
)

// ErrNoCandidate 没有任何执行体满足要求（拒绝理由随错误一起给出）。
var ErrNoCandidate = errors.New("runner: 没有满足要求的执行体")

// MismatchKind 不匹配原因类别（决定调用方的下一步处置）。
type MismatchKind string

const (
	// MismatchMissingCapability 执行体缺少必需能力（含不支持的控制指令）。
	MismatchMissingCapability MismatchKind = "missing_capability"
	// MismatchIsolationInsufficient 隔离档低于要求下限。
	MismatchIsolationInsufficient MismatchKind = "isolation_insufficient"
	// MismatchQuotaInsufficient 执行体容量或当前可用配额不足。
	MismatchQuotaInsufficient MismatchKind = "quota_insufficient"
	// MismatchAffinityConflict 网络区域或工作区亲和不满足。
	MismatchAffinityConflict MismatchKind = "affinity_conflict"
)

// mismatchKinds 类别词表：判定、枚举与文档的同一张表。
var mismatchKinds = []MismatchKind{
	MismatchMissingCapability,
	MismatchIsolationInsufficient,
	MismatchQuotaInsufficient,
	MismatchAffinityConflict,
}

// Valid 报告类别是否在词表内（读 mismatchKinds，与枚举出口同源）。
func (k MismatchKind) Valid() bool { return slices.Contains(mismatchKinds, k) }

// AllMismatchKinds 返回类别词表的全部取值（新切片）。
func AllMismatchKinds() []MismatchKind { return slices.Clone(mismatchKinds) }

// Mismatch 一条可判的不匹配原因。
type Mismatch struct {
	// Kind 原因类别。
	Kind MismatchKind
	// Detail 人读细节（能力名 / 档位 / 资源差额 / 亲和键）。
	Detail string
}

// Verdict 一次匹配结论。
type Verdict struct {
	// OK 执行体满足全部要求。
	OK bool
	// Mismatches 不满足的原因（OK 时为空；顺序确定）。
	Mismatches []Mismatch
}

// Resources 资源声明（执行体容量或本次需求）。
type Resources struct {
	// CPU 可用逻辑核数。
	CPU int
	// MemoryBytes 可用内存字节数。
	MemoryBytes int64
	// Slots 并发槽位数。
	Slots int
}

// Validate 判资源声明非负。
func (r Resources) Validate() error {
	if r.CPU < 0 || r.MemoryBytes < 0 || r.Slots < 0 {
		return fmt.Errorf("runner: 资源声明为负（cpu=%d memory=%d slots=%d）", r.CPU, r.MemoryBytes, r.Slots)
	}
	return nil
}

// Covers 报告 r 是否覆盖 need 的每一项。
func (r Resources) Covers(need Resources) bool {
	return r.CPU >= need.CPU && r.MemoryBytes >= need.MemoryBytes && r.Slots >= need.Slots
}

// spare 返回相对 need 的余量（用于选择时的确定性排序）。
func (r Resources) spare(need Resources) int64 {
	return int64(r.CPU-need.CPU) + (r.MemoryBytes-need.MemoryBytes)/(1<<20) + int64(r.Slots-need.Slots)
}

// Descriptor 一个执行体的能力声明。
type Descriptor struct {
	// ID 执行体标识（留痕与选择排序用；必填）。
	ID string
	// Capabilities 声明提供的能力（`delegate.Capability` 开放词表）。
	Capabilities []delegate.Capability
	// Isolation 隔离档（零值 = 无隔离，显式最弱一档）。
	Isolation backend.Isolation
	// Regions 可服务的网络区域（空 = 不声明任何区域）。
	Regions []string
	// Workspaces 本地可用的工作区身份（空 = 没有任何工作区亲和）。
	Workspaces []artifact.WorkspaceRef
	// Commands 支持的控制指令集合（零值 = 全不支持，fail-closed）。
	Commands controlplane.CommandSupport
	// Capacity 执行体的硬容量上限。
	Capacity Resources
}

// Validate 判执行体声明是否自洽。
func (d Descriptor) Validate() error {
	if strings.TrimSpace(d.ID) == "" {
		return errors.New("runner: 执行体缺 ID（不支持匿名执行体）")
	}
	if !d.Isolation.Valid() {
		return fmt.Errorf("runner: 执行体 %s 的隔离档 %d 越界", d.ID, uint8(d.Isolation))
	}
	if err := d.Capacity.Validate(); err != nil {
		return errors.Wrap(err, "runner: 执行体 "+d.ID)
	}
	seenCaps := make(map[delegate.Capability]bool, len(d.Capabilities))
	for _, c := range d.Capabilities {
		if strings.TrimSpace(string(c)) == "" {
			return fmt.Errorf("runner: 执行体 %s 声明了空能力", d.ID)
		}
		if seenCaps[c] {
			return fmt.Errorf("runner: 执行体 %s 重复声明能力 %q", d.ID, c)
		}
		seenCaps[c] = true
	}
	seenRegions := make(map[string]bool, len(d.Regions))
	for _, region := range d.Regions {
		if strings.TrimSpace(region) == "" {
			return fmt.Errorf("runner: 执行体 %s 声明了空区域", d.ID)
		}
		if seenRegions[region] {
			return fmt.Errorf("runner: 执行体 %s 重复声明区域 %q", d.ID, region)
		}
		seenRegions[region] = true
	}
	seenWS := make(map[string]bool, len(d.Workspaces))
	for _, ws := range d.Workspaces {
		if err := ws.Validate(); err != nil {
			return errors.Wrap(err, "runner: 执行体 "+d.ID+" 的工作区")
		}
		key := workspaceKey(ws)
		if seenWS[key] {
			return fmt.Errorf("runner: 执行体 %s 重复声明工作区 %s", d.ID, key)
		}
		seenWS[key] = true
	}
	return nil
}

// Requirements 一次执行的匹配要求。
type Requirements struct {
	// Capabilities 必需能力。
	Capabilities []delegate.Capability
	// MinIsolation 隔离档下限（零值 = 至少要无隔离，即不设下限）。
	MinIsolation backend.Isolation
	// Region 网络区域（空 = 不要求）。
	Region string
	// Workspaces 必需的工作区亲和（必须全部命中）。
	Workspaces []artifact.WorkspaceRef
	// Commands 必需的控制指令（执行体不支持即缺能力）。
	Commands []controlplane.CommandType
	// Resources 本次需要的资源。
	Resources Resources
}

// Validate 判要求是否自洽。
func (r Requirements) Validate() error {
	if !r.MinIsolation.Valid() {
		return fmt.Errorf("runner: 隔离下限 %d 越界", uint8(r.MinIsolation))
	}
	if err := r.Resources.Validate(); err != nil {
		return errors.Wrap(err, "runner: 执行要求")
	}
	for _, c := range r.Capabilities {
		if strings.TrimSpace(string(c)) == "" {
			return errors.New("runner: 要求了空能力")
		}
	}
	for _, cmd := range r.Commands {
		if !controlplane.IsCommandType(cmd) {
			return fmt.Errorf("runner: 要求的控制指令 %q 不在词表内", cmd)
		}
	}
	for _, ws := range r.Workspaces {
		if err := ws.Validate(); err != nil {
			return errors.Wrap(err, "runner: 要求的工作区")
		}
	}
	return nil
}

// Match 判执行体是否满足要求。available 是调度侧给出的**当前可用量快照**
// （容量上限之外的实时配额）；两者任一不足都判配额不足。
//
// 纯函数：不分配资源、不改状态。声明或要求自身不合法时返回 error（配置错误
// 不是「不匹配」，不能被吞成一条拒绝原因）。
func Match(desc Descriptor, req Requirements, available Resources) (Verdict, error) {
	if err := desc.Validate(); err != nil {
		return Verdict{}, err
	}
	if err := req.Validate(); err != nil {
		return Verdict{}, err
	}
	if err := available.Validate(); err != nil {
		return Verdict{}, errors.Wrap(err, "runner: 可用配额")
	}

	var out []Mismatch
	if missing := delegate.MissingCapabilities(desc.Capabilities, req.Capabilities); len(missing) > 0 {
		out = append(out, Mismatch{
			Kind:   MismatchMissingCapability,
			Detail: "缺能力: " + joinCapabilities(missing),
		})
	}
	if unsupported := unsupportedCommands(desc.Commands, req.Commands); len(unsupported) > 0 {
		out = append(out, Mismatch{
			Kind:   MismatchMissingCapability,
			Detail: "不支持指令: " + strings.Join(unsupported, ", "),
		})
	}
	if !desc.Isolation.AtLeast(req.MinIsolation) {
		out = append(out, Mismatch{
			Kind:   MismatchIsolationInsufficient,
			Detail: fmt.Sprintf("隔离档 %s 低于要求 %s", desc.Isolation, req.MinIsolation),
		})
	}
	if !desc.Capacity.Covers(req.Resources) || !available.Covers(req.Resources) {
		out = append(out, Mismatch{
			Kind: MismatchQuotaInsufficient,
			Detail: fmt.Sprintf("容量 %+v / 可用 %+v 不足需求 %+v",
				desc.Capacity, available, req.Resources),
		})
	}
	if req.Region != "" && !slices.Contains(desc.Regions, req.Region) {
		out = append(out, Mismatch{
			Kind:   MismatchAffinityConflict,
			Detail: fmt.Sprintf("区域 %q 不在执行体可服务列表 %v", req.Region, desc.Regions),
		})
	}
	if missing := missingWorkspaces(desc.Workspaces, req.Workspaces); len(missing) > 0 {
		out = append(out, Mismatch{
			Kind:   MismatchAffinityConflict,
			Detail: "缺工作区: " + strings.Join(missing, ", "),
		})
	}
	return Verdict{OK: len(out) == 0, Mismatches: out}, nil
}

// Select 从候选里选一个满足要求的执行体。
//
// 选择序列确定：**最弱够用隔离优先 → 资源余量最小优先 → ID 字典序**。
// 「最弱够用」与 `delegate.Route` 的最小能力原则同源：满足下限之后，
// 选更强的隔离没有收益，只会扩大资源占用与暴露面。
//
// available 给每个候选的实时可用量；nil 或返回非法值即配置错误（fail-closed，
// 不静默当成「无限」）。没有任何候选满足时返回 `ErrNoCandidate`，错误里带
// 每个候选的拒绝原因——调用方要能回答「为什么没排上」。
func Select(req Requirements, descs []Descriptor, available func(Descriptor) Resources) (Descriptor, error) {
	if err := req.Validate(); err != nil {
		return Descriptor{}, err
	}
	if available == nil {
		return Descriptor{}, errors.New("runner: 未提供可用量快照（配额判据不可缺省）")
	}
	type candidate struct {
		desc Descriptor
	}
	var cands []candidate
	var reasons []string
	for i, desc := range descs {
		if err := desc.Validate(); err != nil {
			return Descriptor{}, errors.Wrap(err, fmt.Sprintf("runner: 候选[%d]", i))
		}
		avail := available(desc)
		if err := avail.Validate(); err != nil {
			return Descriptor{}, errors.Wrap(err, "runner: 候选 "+desc.ID+" 的可用量")
		}
		verdict, err := Match(desc, req, avail)
		if err != nil {
			return Descriptor{}, err
		}
		if verdict.OK {
			cands = append(cands, candidate{desc: desc})
			continue
		}
		reasons = append(reasons, describeMismatches(desc.ID, verdict.Mismatches))
	}
	if len(cands) == 0 {
		if len(descs) == 0 {
			return Descriptor{}, errors.Wrap(ErrNoCandidate, "runner: 没有候选执行体")
		}
		return Descriptor{}, errors.Wrap(ErrNoCandidate,
			"runner: 无执行体满足要求（"+strings.Join(reasons, "; ")+"）")
	}
	slices.SortStableFunc(cands, func(a, b candidate) int {
		if a.desc.Isolation != b.desc.Isolation {
			if a.desc.Isolation < b.desc.Isolation {
				return -1
			}
			return 1
		}
		as, bs := a.desc.Capacity.spare(req.Resources), b.desc.Capacity.spare(req.Resources)
		switch {
		case as < bs:
			return -1
		case as > bs:
			return 1
		}
		return strings.Compare(a.desc.ID, b.desc.ID)
	})
	return cands[0].desc, nil
}

func unsupportedCommands(support controlplane.CommandSupport, required []controlplane.CommandType) []string {
	var out []string
	seen := make(map[controlplane.CommandType]bool, len(required))
	for _, cmd := range required {
		if seen[cmd] || support.Supports(cmd) {
			continue
		}
		seen[cmd] = true
		out = append(out, string(cmd))
	}
	return out
}

func missingWorkspaces(have, need []artifact.WorkspaceRef) []string {
	index := make(map[string]bool, len(have))
	for _, ws := range have {
		index[workspaceKey(ws)] = true
	}
	var out []string
	seen := make(map[string]bool, len(need))
	for _, ws := range need {
		key := workspaceKey(ws)
		if index[key] || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

// workspaceKey 无歧义编码工作区三元组（长度前缀防分隔符碰撞，issue #613）。
func workspaceKey(ws artifact.WorkspaceRef) string {
	return strconv.Itoa(len(ws.ID)) + ":" + ws.ID + "|" + strconv.Itoa(len(ws.Scope)) + ":" + ws.Scope + "|" + strconv.Itoa(len(ws.Owner)) + ":" + ws.Owner
}

func joinCapabilities(caps []delegate.Capability) string {
	parts := make([]string, len(caps))
	for i, c := range caps {
		parts[i] = string(c)
	}
	return strings.Join(parts, ", ")
}

func describeMismatches(id string, mismatches []Mismatch) string {
	parts := make([]string, len(mismatches))
	for i, m := range mismatches {
		parts[i] = string(m.Kind) + ": " + m.Detail
	}
	return id + "（" + strings.Join(parts, "; ") + "）"
}
