package checkpoint

// 显式重开/重跑的决定出口（issue #561）：宿主对「已终结运行的指定步骤」
// 表态的唯一 API 面。判据面与 BuildPlan 完全同一份——opts 不引入第二套
// 依赖闭包，也不引入第二套级联算法；只做「按声明豁免终态闸」与
// 「重开/重跑语义」两件事。语义与边界细则见 BuildPlanWithOptions。

import "github.com/yi-nology/goagent-kernel/contract"

// BuildPlanOptions BuildPlan 的显式决定项——宿主对「已终结运行的指定步骤」
// 表态的**唯一出口**（issue #561）。
//
// 此前该决定没有 API 面：唯一路径是把快照 Status 伪造成非终态值再喂判据面，
// 或手工删改 Done 并自己手算后继的级联裁剪——伪造快照让假状态进入可信边界
// 判据，与「续跑前提 = 快照可信」（checkpoint.go）直接冲突；各宿主各造伪造
// 姿势，重开语义漂移。零值 = 与 BuildPlan 逐字同行为（旧调用零感知）。
type BuildPlanOptions struct {
	// Reopen 显式重开：把这些**已完成且可信**的步骤重置为待执行，并按内核
	// 既有的依赖闭包判据级联重开其后继（后继的可信完成建立在被重开步骤之上，
	// 一并不再采信）。级联由内核算——就是日常续跑可信边界的同一副判据
	// （computeSatisfied），宿主不手算后继清单；被级联改判的步骤显形在
	// Plan.Reopened。
	//
	// 声明了图外 ID（含空串）不静默忽略：报 AnomalyDeclarationNotInGraph，
	// 该条声明不生效。对本来就待执行的步骤声明是 no-op（该步照常在 Run 里），
	// 但仍构成「重开这次运行」的有效决定——终态闸按它豁免。
	Reopen []string

	// ForceRun 显式重跑：把已完成（且可信）的步骤重新纳入本次执行，
	// **不级联**——它的完成记录仍算可信，后继照旧跳过（要连后继一起重开，
	// 用 Reopen）。典型场景：已终态的运行上换参数重跑指定环节。
	//
	// 声明了图外 ID（含空串）同样报 AnomalyDeclarationNotInGraph、不生效；
	// 对本来就待执行的步骤声明是 no-op。
	ForceRun []string
}

// collectDeclared 校验一批显式声明（Reopen / ForceRun），返回**生效**的声明集
// （图内 ID）。图外 ID（含空串）报 AnomalyDeclarationNotInGraph 且不生效——
// 「声明了却没生效」必须显形：静默忽略的声明比不声明更糟（宿主以为重开已经
// 发生，实际这次运行原样续跑）。
func collectDeclared(declared []string, inGraph map[string]bool, p *Plan, verb string) map[string]bool {
	if len(declared) == 0 {
		return nil
	}
	valid := make(map[string]bool, len(declared))
	for _, id := range declared {
		if inGraph[id] {
			valid[id] = true
			continue
		}
		detail := "显式" + verb + "声明的步骤不在当前编排图内，声明不生效"
		if id == "" {
			detail = "显式" + verb + "声明的步骤 ID 为空，声明不生效"
		}
		p.addAnomaly(AnomalyDeclarationNotInGraph, id, detail)
	}
	return valid
}

// cloneSatisfied 复制可信集（显式重跑改判前另抄一份——快照口径的可信集还要
// 供失序异常判据用，不得被改判反写）。
func cloneSatisfied(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// BuildPlanWithOptions 带宿主显式决定的 BuildPlan（issue #561）。
// 纯函数，无副作用；零值 opts 与 BuildPlan 逐字同行为（BuildPlan 就是本函数
// 的零值特例）。
//
// 判据面与 BuildPlan **完全同一份**：净化编排图、按依赖闭包算可信边界、
// 按依赖拓扑排 Run 序——opts 不改变其中任何一条，只做两件事：
//
//   - **重开/重跑语义**（见 BuildPlanOptions 两字段）。Reopen 的级联裁剪
//     复用同一份依赖闭包：把被重开步骤按「未完成」重新参与判定，后继的
//     可信性由闭包自动重算——不存在第二套级联算法。被改判的步骤显形在
//     Plan.Reopened。
//   - **终态闸按声明豁免**。快照为已知终态且图内有待执行步骤时，零值口径
//     报 AnomalyCompleteWithPending 并作废计划（内核不替宿主决定是否重开）；
//     这里只要 Reopen / ForceRun 声明了**至少一个图内步骤**，即视为宿主已
//     显式决定重开这次运行，计划照常给出（Plan.Reopened 显形改判面）。
//     词表外状态（contract.StatusUnknown）**不豁免**（issue #219 同一条口径：
//     「判不了」不是放行的理由——宿主若确认该状态是终态，应先把快照 Status
//     修正为真实的终态值再重判，而不是靠声明绕过分类）。
//
// # 异常判据仍按快照自身的口径
//
// 失序报告（AnomalyDoneOutOfOrder）判的是**快照本身**说不说得清来历：
// 由重开声明级联改判的步骤（快照里本来说得清）不新增异常——那是宿主显式
// 决定的结果，Plan.Reopened 已点名；快照里本来就失序的步骤照旧报告。
// 换图收缩（AnomalyDoneNotInGraph）与声明互相独立：两边各自照常，互不吞并。
func BuildPlanWithOptions(graph []StepDef, snap *Snapshot, opts BuildPlanOptions) Plan {
	var p Plan

	// 净化编排图：剔空 ID、去重（保留首次出现处 → 保证同一图必得同一计划）。
	seen := make(map[string]bool, len(graph))
	ids := make([]string, 0, len(graph))
	steps := make([]StepDef, 0, len(graph))
	for _, s := range graph {
		switch {
		case s.ID == "":
			p.addAnomaly(AnomalyEmptyStepID, "", "步骤 ID 为空，已从编排图剔除")
		case seen[s.ID]:
			p.addAnomaly(AnomalyDuplicateStep, s.ID, "编排图内步骤 ID 重复，只保留首次出现处")
		default:
			seen[s.ID] = true
			ids = append(ids, s.ID)
			steps = append(steps, s)
		}
	}

	// 显式决定先于一切判定做校验：图外 ID（含空串）点名报告、不生效。
	reopenDeclared := collectDeclared(opts.Reopen, seen, &p, "重开")
	forceDeclared := collectDeclared(opts.ForceRun, seen, &p, "重跑")

	if snap == nil {
		p.Run = ids
		return p
	}

	done := make(map[string]bool, len(snap.Done))
	for _, id := range snap.Done {
		if id != "" {
			done[id] = true
		}
	}
	for _, id := range snap.Done {
		if id != "" && !seen[id] {
			p.addAnomaly(AnomalyDoneNotInGraph, id, "快照记为已完成，但当前编排图无此步骤")
		}
	}

	specs := make([]depSpec, len(steps))
	for i, s := range steps {
		specs[i] = resolveSpec(s)
	}
	index := make(map[string]int, len(ids))
	for i, id := range ids {
		index[id] = i
	}

	// 可信完成集。未声明依赖时它就是「连续已完成的前缀」，与旧口径逐字等价。
	satisfied := computeSatisfied(ids, specs, done)
	// 快照口径的可信集另存一份：失序异常判的是快照本身说不说得清来历，
	// 不得被后面的重开/重跑改判反写。
	snapshotSatisfied := satisfied

	// Reopened 在 ForceRun 之前取值：ForceRun 不丢弃完成记录（不级联），
	// 不进 Reopened。
	var reopened []string
	if len(reopenDeclared) > 0 {
		// 显式重开：被重开的步骤按「未完成」重新参与同一份依赖闭包——
		// 级联（后继的前驱不再可信 → 一并不采信）由 fixed point 自动给出，
		// 没有第二套级联算法。
		doneReopened := make(map[string]bool, len(done))
		for id := range done {
			if !reopenDeclared[id] {
				doneReopened[id] = true
			}
		}
		satisfied = computeSatisfied(ids, specs, doneReopened)
		for _, id := range ids {
			if done[id] && snapshotSatisfied[id] && !satisfied[id] {
				reopened = append(reopened, id)
			}
		}
	}
	if len(forceDeclared) > 0 {
		// 显式重跑：只把目标改判为待执行，不动它的前驱与后继（不级联）。
		// 另抄一份再改：snapshotSatisfied 不得被共享改写。
		satisfied = cloneSatisfied(satisfied)
		for id := range forceDeclared {
			delete(satisfied, id)
		}
	}
	p.Reopened = reopened

	skip := make([]string, 0, len(ids))
	run := make([]string, 0, len(ids))
	for _, id := range ids {
		if satisfied[id] {
			skip = append(skip, id)
		} else {
			run = append(run, id)
		}
	}
	p.Skip, p.Run = skip, run

	if anyDeclared(specs) {
		// 声明过依赖：逐点点名——谁完成了但前驱没满足。
		// 判的是快照口径的可信集：重开级联改判的步骤不在此列（Reopened 已点名）。
		for i, id := range ids {
			if !done[id] || snapshotSatisfied[id] {
				continue
			}
			pred, status := firstUnsatisfiedPred(i, ids, specs, snapshotSatisfied, done, index)
			p.addAnomaly(AnomalyDoneOutOfOrder, id, untrustedDetail(id, pred, status))
		}
		// 待执行顺序：依赖拓扑序。图顺序本就与依赖一致时，与图顺序逐字相同。
		p.Run = topoRun(specs, index, run)
	} else {
		// 纯有序链：旧口径——一条异常、不点名、文案逐字不变。
		for _, id := range ids {
			if done[id] && !snapshotSatisfied[id] {
				p.addAnomaly(AnomalyDoneOutOfOrder, "",
					"已完成步骤不是编排图的前缀，其后的完成记录不采信")
				break
			}
		}
	}

	// 已终结的运行不被自动重开：把已算出的计划作废，交给宿主显式决定。
	// 决定出口（issue #561）：BuildPlanWithOptions 声明 Reopen / ForceRun，
	// 至少一个**图内**步骤的声明即视为宿主已表态，终态闸按它豁免、计划照常
	// 给出（图外声明不豁免——它被点名报告且不生效，半截的豁免比不豁免更危险）。
	// 词表外状态同宽处理（issue #219）：它可能是宿主自定义的终态，「判不了」
	// 不是放行的理由——按阻塞侧处理（与 Reconcile 对未登记闸态同一条口径），
	// 而不是 fail-open 成「可续跑」；声明豁免不了分类。
	switch contract.ClassifyStatus(snap.Status) {
	case contract.StatusTerminal:
		if len(p.Run) > 0 && len(reopenDeclared)+len(forceDeclared) == 0 {
			p.addAnomaly(AnomalyCompleteWithPending, "",
				"快照标记运行已终结但仍有未完成步骤，内核不自动重开；确需重开/重跑指定步骤，用 BuildPlanWithOptions 声明 Reopen/ForceRun")
			p.Skip, p.Run, p.Reopened = nil, nil, nil
		}
	case contract.StatusUnknown:
		if len(p.Run) > 0 {
			p.addAnomaly(AnomalyUnknownStatus, "",
				"快照状态 "+snap.Status+" 不在已知词表内（可能是宿主自定义终态），内核不自动续跑，需宿主显式决定")
			p.Skip, p.Run, p.Reopened = nil, nil, nil
		}
	}

	return p
}
