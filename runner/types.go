// types.go —— 执行体能力声明、匹配要求与不匹配原因词表。
//
// 从 runner.go 按「声明与自洽校验 vs Match/Select 纯函数判据」拆出：
// 调度方构造 Descriptor / Requirements 只需看本文件，匹配与确定性选路集中在 runner.go。
package runner

import (
	"slices"
	"strings"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/artifact"
	"github.com/yi-nology/goagent-kernel/backend"
	"github.com/yi-nology/goagent-kernel/controlplane"
	"github.com/yi-nology/goagent-kernel/delegate"
)

// ErrNoCandidate 没有任何执行体满足要求（拒绝理由随错误一起给出）。
var ErrNoCandidate = errors.New("runner: 没有满足要求的执行体")

// 以下为**确定性校验失败**的哨兵族（issue #692）：每次调用 errors.New 产生
// 新错误值，宿主无法 errors.Is 分流（缺 ID、越界、重复声明、缺代次各有不同
// 处置），只能匹配中文文案——文案即协议，一改即静默失效。与 ErrNoCandidate
// 同一登记纪律：docs/error-semantics.md 同步登记，apilifecheck 门禁把关。
//
// 文案分工：哨兵携带**稳定短语**（errors.Is 判定位 + 排障锚点），调用点用
// errors.Wrap/Wrapf 携带定位上下文（哪个执行体、哪个值）。
var (
	// ErrMissingActorID 执行体标识缺失（声明缺 ID、转移输入缺执行体 ID 同类）。
	ErrMissingActorID = errors.New("runner: 执行体缺 ID")
	// ErrMissingEpoch 缺旧代次——0 不是一次真实授权。
	ErrMissingEpoch = errors.New("runner: 缺旧代次")
	// ErrIsolationOutOfRange 隔离档取值越界（声明档或要求下限）。
	ErrIsolationOutOfRange = errors.New("runner: 隔离档越界")
	// ErrEmptyCapability 能力串为空（声明里或要求里）。
	ErrEmptyCapability = errors.New("runner: 能力为空")
	// ErrDuplicateCapability 同一能力重复声明。
	ErrDuplicateCapability = errors.New("runner: 能力重复声明")
	// ErrEmptyRegion 区域串为空。
	ErrEmptyRegion = errors.New("runner: 区域为空")
	// ErrDuplicateRegion 同一区域重复声明。
	ErrDuplicateRegion = errors.New("runner: 区域重复声明")
	// ErrDuplicateWorkspace 同一工作区身份重复声明。
	ErrDuplicateWorkspace = errors.New("runner: 工作区重复声明")
	// ErrNegativeResource 资源声明为负（CPU / 内存 / 槽位任一）。
	ErrNegativeResource = errors.New("runner: 资源声明为负")
	// ErrUnknownCommand 要求的控制指令不在词表内。
	ErrUnknownCommand = errors.New("runner: 控制指令不在词表内")
	// ErrUnknownObservation 观测取值不在词表内（心跳 / 副作用）。
	ErrUnknownObservation = errors.New("runner: 观测不在词表内")
	// ErrMissingAvailable 未提供可用量快照——配额判据不可缺省。
	ErrMissingAvailable = errors.New("runner: 未提供可用量快照")
)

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
		return errors.Wrapf(ErrNegativeResource, "cpu=%d memory=%d slots=%d", r.CPU, r.MemoryBytes, r.Slots)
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
		return errors.Wrap(ErrMissingActorID, "不支持匿名执行体")
	}
	if !d.Isolation.Valid() {
		return errors.Wrapf(ErrIsolationOutOfRange, "执行体 %s 档位 %d", d.ID, uint8(d.Isolation))
	}
	if err := d.Capacity.Validate(); err != nil {
		return errors.Wrap(err, "runner: 执行体 "+d.ID)
	}
	seenCaps := make(map[delegate.Capability]bool, len(d.Capabilities))
	for _, c := range d.Capabilities {
		if strings.TrimSpace(string(c)) == "" {
			return errors.Wrapf(ErrEmptyCapability, "执行体 %s 声明了空能力", d.ID)
		}
		if seenCaps[c] {
			return errors.Wrapf(ErrDuplicateCapability, "执行体 %s 声明了 %q", d.ID, c)
		}
		seenCaps[c] = true
	}
	seenRegions := make(map[string]bool, len(d.Regions))
	for _, region := range d.Regions {
		if strings.TrimSpace(region) == "" {
			return errors.Wrapf(ErrEmptyRegion, "执行体 %s 声明了空区域", d.ID)
		}
		if seenRegions[region] {
			return errors.Wrapf(ErrDuplicateRegion, "执行体 %s 声明了 %q", d.ID, region)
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
			return errors.Wrapf(ErrDuplicateWorkspace, "执行体 %s 声明了 %s", d.ID, key)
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
		return errors.Wrapf(ErrIsolationOutOfRange, "下限 %d", uint8(r.MinIsolation))
	}
	if err := r.Resources.Validate(); err != nil {
		return errors.Wrap(err, "runner: 执行要求")
	}
	for _, c := range r.Capabilities {
		if strings.TrimSpace(string(c)) == "" {
			return errors.Wrap(ErrEmptyCapability, "要求里出现空能力")
		}
	}
	for _, cmd := range r.Commands {
		if !controlplane.IsCommandType(cmd) {
			return errors.Wrapf(ErrUnknownCommand, "指令 %q", cmd)
		}
	}
	for _, ws := range r.Workspaces {
		if err := ws.Validate(); err != nil {
			return errors.Wrap(err, "runner: 要求的工作区")
		}
	}
	return nil
}
