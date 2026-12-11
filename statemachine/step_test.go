package statemachine

import (
	"strings"
	"testing"

	"github.com/oekit/pkg/errors"
)

// 全转移表覆盖（DONE_CHECKLIST 2.6：合法转移每条 ≥1 正用例、非法转移 ≥1 负用例）。
//
// issue #636 把两条用例从**手写清单**升级为**表派生**：旧版 TestLegalTransitions
// 手写 10 条，漏掉 transitions 里真实存在的 running→interrupted 与
// waiting_approval→cancelled 两条合法边（INVARIANTS.md state-transition 行
// 登记的缺口）；负用例也是手写补集，表加一条边它不会跟着变。
// 现在正用例逐条遍历两张表（transitions + compensations），负用例取
// 「词表全积 − 表边」的派生补集——表怎么变，用例就怎么变，不再有手写副本。
func TestLegalTransitions(t *testing.T) {
	edges := declaredEdges()
	if len(edges) == 0 {
		t.Fatal("转移表为空——表派生判据失去前提")
	}
	positive := 0
	for from, tos := range edges {
		if !from.Valid() {
			t.Errorf("转移表的出边起点 %q 不在词表内——表与词表脱钩", from)
		}
		for _, to := range tos {
			if !to.Valid() {
				t.Errorf("转移表 %s 的出边终点 %q 不在词表内——表与词表脱钩", from, to)
			}
			if !CanTransition(from, to) {
				t.Errorf("期望合法: %s → %s", from, to)
			}
			if err := CheckTransition(from, to); err != nil {
				t.Errorf("CheckTransition(%s, %s) 应为 nil，实得 %v", from, to, err)
			}
			positive++
		}
	}
	if positive < 2 {
		t.Fatalf("表派生正用例数 %d 异常——两张表的派生出了问题", positive)
	}
}

func TestIllegalTransitions(t *testing.T) {
	edges := declaredEdges()
	negative := 0
	for _, from := range allStepStatuses() {
		for _, to := range allStepStatuses() {
			if hasEdge(edges, from, to) {
				continue
			}
			if CanTransition(from, to) {
				t.Errorf("期望非法（不在转移表）: %s → %s", from, to)
			}
			err := CheckTransition(from, to)
			if !errors.Is(err, ErrIllegalTransition) {
				t.Errorf("词表内非法转移应报 ErrIllegalTransition: %s → %s，实得 %v", from, to, err)
			}
			negative++
		}
	}
	if negative == 0 {
		t.Fatal("派生负用例数为 0——转移表把词表全积吃满了，这不可能")
	}
}

// declaredEdges 两张表（自行推进 + 补偿）合并出的「全部已声明合法边」。
// 唯一的边清单来源就是这两张表；任何用例都不得再抄一份。
func declaredEdges() map[StepStatus][]StepStatus {
	edges := make(map[StepStatus][]StepStatus, len(transitions)+len(compensations))
	for from, tos := range transitions {
		edges[from] = append(edges[from], tos...)
	}
	for from, tos := range compensations {
		edges[from] = append(edges[from], tos...)
	}
	return edges
}

func hasEdge(edges map[StepStatus][]StepStatus, from, to StepStatus) bool {
	for _, next := range edges[from] {
		if next == to {
			return true
		}
	}
	return false
}

// TestCanTransitionFollowsTransitionTables 反向验证的常驻形式（与
// TestTerminalFollowsTransitionTable 同形，issue #636）：临时删一条
// transitions 出边、临时删一条 compensations 出边，CanTransition 必须立即
// 跟随——判定面读的是表，不是任何手抄清单。硬编码清单在表变化后仍说旧答案，
// 正是手写用例时代的失效场景。
func TestCanTransitionFollowsTransitionTables(t *testing.T) {
	if !CanTransition(StatusRunning, StatusInterrupted) {
		t.Fatal("前置不成立：running → interrupted 当前应合法")
	}
	saved := transitions[StatusRunning]
	transitions[StatusRunning] = []StepStatus{StatusSucceeded, StatusFailed, StatusWaitingApproval}
	defer func() { transitions[StatusRunning] = saved }()
	if CanTransition(StatusRunning, StatusInterrupted) {
		t.Fatal("删掉 running → interrupted 出边后 CanTransition 仍放行——判定面没有读转移表")
	}

	if !CanTransition(StatusFailed, StatusRolledBack) {
		t.Fatal("前置不成立：failed → rolled_back 当前应合法（补偿迁移）")
	}
	savedComp := compensations[StatusFailed]
	delete(compensations, StatusFailed)
	defer func() { compensations[StatusFailed] = savedComp }()
	if CanTransition(StatusFailed, StatusRolledBack) {
		t.Fatal("删掉补偿边后 CanTransition 仍放行——判定面没有读补偿表")
	}
}

func TestRequiresApproval(t *testing.T) {
	cases := map[StepType]bool{
		TypeReadonly: false,
		TypePlan:     true,
		TypeExecute:  true,
		TypeApproval: false,
		TypeVerify:   false,
	}
	for typ, want := range cases {
		if got := RequiresApproval(typ); got != want {
			t.Errorf("RequiresApproval(%s)=%v, want %v", typ, got, want)
		}
	}
}

// TestTerminal 12 个环节状态全覆盖（旧用例只列了 5 个终态，failed /
// interrupted / cancelled 三个「无争议也无人钉」的状态因此漂了很久——
// issue #354）。期望值来自 stepVocabulary 的唯一口径。
func TestTerminal(t *testing.T) {
	for _, tc := range stepVocabulary {
		if got := IsTerminal(tc.status); got != tc.wantTerminal {
			t.Errorf("IsTerminal(%s) = %v, want %v", tc.status, got, tc.wantTerminal)
		}
	}
}

// TestStepTypeValid 词表外取值必须可判定：宿主需要区分「这个类别免审」与
// 「内核不认识这个类别」。
func TestStepTypeValid(t *testing.T) {
	valid := []StepType{
		TypeReadonly, TypePlan, TypeApproval, TypeExecute, TypeVerify,
		// 写法变体归一后仍属词表内（同一类别，不是新类别）。
		"PLAN", " plan ", "Execute", "READONLY", " verify ",
	}
	for _, typ := range valid {
		if !typ.Valid() {
			t.Errorf("StepType(%q).Valid() 应为 true", typ)
		}
	}
	invalid := []StepType{"", "remediate", "PLANN", "exec", "审批", "approval "}
	// "approval " 归一后合法，单列出来说明它不是非法值。
	invalid = invalid[:len(invalid)-1]
	for _, typ := range invalid {
		if typ.Valid() {
			t.Errorf("StepType(%q).Valid() 应为 false", typ)
		}
	}
}

// TestRequiresApprovalFailClosed 审批类判定面的沉默必须落在**最严**一侧：
// 词表外类别（含大小写变体写成词表外）一律要求审批，不得判免审。
func TestRequiresApprovalFailClosed(t *testing.T) {
	cases := []struct {
		typ  StepType
		want bool
	}{
		{TypeReadonly, false},
		{TypePlan, true},
		{TypeApproval, false},
		{TypeExecute, true},
		{TypeVerify, false},
		// 大小写/空白变体与规范形态结论一致。
		{"PLAN", true},
		{"Execute", true},
		{" plan ", true},
		{"READONLY", false},
		{" verify ", false},
		// 词表外：保守侧（要求审批）。
		{"remediate", true},
		{"", true},
		{"PLANN", true},
		{"审批", true},
	}
	for _, c := range cases {
		if got := RequiresApproval(c.typ); got != c.want {
			t.Errorf("RequiresApproval(%q)=%v, want %v", c.typ, got, c.want)
		}
	}
}

// TestMustTransitionUnknownStatus 「状态不在词表内」必须与「非法转移」分成
// 两条可判定的错误：前者是「读不懂」，后者是「迁移写错了」，排障方向完全不同。
func TestMustTransitionUnknownStatus(t *testing.T) {
	unknownFrom := CheckTransition(StepStatus("bogus"), StatusRunning)
	if unknownFrom == nil {
		t.Fatal("词表外 from 必须报错")
	}
	if !errors.Is(unknownFrom, ErrUnknownStatus) {
		t.Fatalf("词表外 from 应报 ErrUnknownStatus，实得 %v", unknownFrom)
	}
	if errors.Is(unknownFrom, ErrIllegalTransition) {
		t.Fatalf("词表外 from 不得被报成非法转移：%v", unknownFrom)
	}
	if strings.Contains(unknownFrom.Error(), "非法状态转移") {
		t.Fatalf("词表外 from 的错误文案不得含「非法状态转移」：%v", unknownFrom)
	}

	unknownTo := CheckTransition(StatusCreated, StepStatus("bogus"))
	if !errors.Is(unknownTo, ErrUnknownStatus) {
		t.Fatalf("词表外 to 应报 ErrUnknownStatus，实得 %v", unknownTo)
	}
	if strings.Contains(unknownTo.Error(), "非法状态转移") {
		t.Fatalf("词表外 to 的错误文案不得含「非法状态转移」：%v", unknownTo)
	}

	// 词表内但迁移非法：报 ErrIllegalTransition，不是未知状态。
	illegal := CheckTransition(StatusCreated, StatusApproved)
	if !errors.Is(illegal, ErrIllegalTransition) {
		t.Fatalf("非法迁移应报 ErrIllegalTransition，实得 %v", illegal)
	}
	if errors.Is(illegal, ErrUnknownStatus) {
		t.Fatalf("非法迁移不得被报成未知状态：%v", illegal)
	}
	if !strings.Contains(illegal.Error(), "非法状态转移") {
		t.Fatalf("非法迁移的文案应保留「非法状态转移」：%v", illegal)
	}
}

// TestStepStatusValid 全部规范状态必须 Valid，词表外一律 false。
func TestStepStatusValid(t *testing.T) {
	valid := []StepStatus{
		StatusCreated, StatusRunning, StatusWaitingApproval, StatusApproved,
		StatusRejected, StatusExpired, StatusSucceeded, StatusFailed,
		StatusInterrupted, StatusRolledBack, StatusSkipped, StatusCancelled,
	}
	for _, s := range valid {
		if !s.Valid() {
			t.Errorf("StepStatus(%q).Valid() 应为 true", s)
		}
	}
	// "RUNNING" / "running " 是合法状态 running 的写法变体（issue #373），
	// 归一后为 true；真词表外用 bogus / degraded 这类形态。
	for _, s := range []StepStatus{"", "bogus", "RUNNNG", "degraded", "status "} {
		if s.Valid() {
			t.Errorf("StepStatus(%q).Valid() 应为 false", s)
		}
	}
}

// TestRunningToSkipped_FailedSkipEdge issue #678 方案 A：running→skipped
// 出边的语义钉子——「失败跳过记完成」（sop.FailSkip 的状态面结论）。
// workflow PolicySkip 先重试满额度再收口 skipped；skipped 是终态，
// IsTerminal 派生自动跟随（本表不加清单）。
func TestRunningToSkipped_FailedSkipEdge(t *testing.T) {
	if !CanTransition(StatusRunning, StatusSkipped) {
		t.Fatal("running→skipped（失败跳过记完成）应合法")
	}
	if err := CheckTransition(StatusRunning, StatusSkipped); err != nil {
		t.Fatalf("CheckTransition: %v", err)
	}
	if !IsTerminal(StepStatus(StatusSkipped)) {
		t.Fatal("skipped 仍是终态（出边添加不改变终态结论）")
	}
	// 计划级跳过（created→skipped）与失败级跳过（running→skipped）并存：
	// 同一终态词承载两种到达路径，读面不区分到达路径（要区分看事件面）。
	if !CanTransition(StatusCreated, StatusSkipped) {
		t.Fatal("计划级 skipped 原边不得回退")
	}
}

// TestCreatedToFailed_ExecuteTimeFailure issue #678：created→failed 出边——
// 节点未起跑即失败（输入解析/装配期），同属「到达 failed 终态」的合法路径；
// 与 running→failed（执行期失败）并存。
func TestCreatedToFailed_ExecuteTimeFailure(t *testing.T) {
	if !CanTransition(StatusCreated, StatusFailed) {
		t.Fatal("created→failed（执行前失败）应合法")
	}
	if err := CheckTransition(StatusCreated, StatusFailed); err != nil {
		t.Fatalf("CheckTransition: %v", err)
	}
	if !IsTerminal(StepStatus(StatusFailed)) {
		t.Fatal("failed 仍是终态")
	}
}

// TestMustTransitionAlias #694：Deprecated 别名与 CheckTransition 行为逐字一致。
//
// 别名期存在的意义是「老调用点不改也能编译」——但**行为必须逐字一致**
// （同一个错误哨兵、同一份文案），否则老调用点会得到不同的诊断结论。
func TestMustTransitionAlias(t *testing.T) {
	if err := MustTransition(StatusCreated, StatusRunning); err != nil {
		t.Fatalf("合法迁移不应报错: %v", err)
	}
	errAlias := MustTransition(StatusCreated, StatusApproved)
	errNew := CheckTransition(StatusCreated, StatusApproved)
	if errAlias == nil || errNew == nil {
		t.Fatal("非法迁移应报错")
	}
	if errAlias.Error() != errNew.Error() {
		t.Fatalf("别名与新名的错误文案应逐字一致：%q vs %q", errAlias.Error(), errNew.Error())
	}
	if !errors.Is(errAlias, ErrIllegalTransition) {
		t.Fatalf("别名应仍报 ErrIllegalTransition，实得 %v", errAlias)
	}
	unknownAlias := MustTransition(StepStatus("bogus"), StatusRunning)
	unknownNew := CheckTransition(StepStatus("bogus"), StatusRunning)
	if !errors.Is(unknownAlias, ErrUnknownStatus) || !errors.Is(unknownNew, ErrUnknownStatus) {
		t.Fatalf("词表外应报 ErrUnknownStatus：别名 %v / 新名 %v", unknownAlias, unknownNew)
	}
}
