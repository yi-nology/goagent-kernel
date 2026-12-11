package invocation_test

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/invocation"
	"github.com/yi-nology/goagent-kernel/invocation/invocationtest"
)

// TestCanTransition 合法转移表逐条钉住。
//
// 这张表是账本的**判据本体**：宿主实现若与它不一致，恢复路径就会各判一套
// （各判一套 = 漂移到没人发现为止）。
func TestCanTransition(t *testing.T) {
	legal := [][2]invocation.State{
		{invocation.StatePlanned, invocation.StateApproved},
		{invocation.StatePlanned, invocation.StateExecuting},
		{invocation.StatePlanned, invocation.StateRejected},
		{invocation.StateApproved, invocation.StateExecuting},
		{invocation.StateApproved, invocation.StateRejected},
		{invocation.StateExecuting, invocation.StateApplied},
		{invocation.StateExecuting, invocation.StateUncertain},
		{invocation.StateExecuting, invocation.StateFailed},
		{invocation.StateUncertain, invocation.StateApplied},
		{invocation.StateUncertain, invocation.StateExecuting},
		{invocation.StateApplied, invocation.StateResultRecorded},
	}
	for _, p := range legal {
		if !invocation.CanTransition(p[0], p[1]) {
			t.Fatalf("合法转移被拒: %s → %s", p[0], p[1])
		}
	}

	illegal := [][2]invocation.State{
		{invocation.StatePlanned, invocation.StateApplied},
		{invocation.StatePlanned, invocation.StateResultRecorded},
		{invocation.StateApplied, invocation.StateExecuting},
		{invocation.StateExecuting, invocation.StateResultRecorded},
		{invocation.StateRejected, invocation.StateExecuting},
		{invocation.StateFailed, invocation.StateExecuting},
		{invocation.StateResultRecorded, invocation.StateApplied},
		{invocation.StatePlanned, invocation.State("bogus")},
		{invocation.State("bogus"), invocation.StateApplied},
	}
	for _, p := range illegal {
		if invocation.CanTransition(p[0], p[1]) {
			t.Fatalf("非法转移被放行: %s → %s", p[0], p[1])
		}
	}
}

// TestKnown 词表封闭：读不懂的状态不是「还没初始化」。
func TestKnown(t *testing.T) {
	for _, s := range []invocation.State{
		invocation.StatePlanned, invocation.StateApproved, invocation.StateExecuting,
		invocation.StateApplied, invocation.StateUncertain, invocation.StateRejected,
		invocation.StateFailed, invocation.StateResultRecorded,
	} {
		if !invocation.Known(s) {
			t.Fatalf("词表内状态被判未知: %s", s)
		}
	}
	if invocation.Known(invocation.State("bogus")) {
		t.Fatal("词表外状态被判已知")
	}
}

// TestValidMirrorOfKnown Valid() 与 Known 别名必须逐字同结论（issue #697）：
// 别名收敛期内两出口分叉 = 判据双源，正是本单要消灭的形态。
func TestValidMirrorOfKnown(t *testing.T) {
	for _, s := range append(invocation.AllStates(), invocation.State("bogus")) {
		if s.Valid() != invocation.Known(s) {
			t.Fatalf("Valid 与 Known 对 %s 结论分叉：Valid=%v Known=%v", s, s.Valid(), invocation.Known(s))
		}
	}
}

// TestAllStates 枚举出口与判定谓词**双向**一致（单向断言会漏掉「表里有
// 但没导出」）。
//
// 这条是「枚举出口读的就是那张表」的牙齿：出口若另抄一份清单，两边会分叉，
// 而分叉的方向恰好是「宿主看不到内核新增的取值」。
func TestAllStates(t *testing.T) {
	all := invocation.AllStates()
	if len(all) != 8 {
		t.Fatalf("状态词表应为 8 值，got %d（%v）", len(all), all)
	}
	for _, s := range all {
		if !invocation.Known(s) {
			t.Fatalf("枚举出口给出的状态 %s 不被判已知——出口与词表分叉了", s)
		}
	}
	for _, s := range []invocation.State{
		invocation.StatePlanned, invocation.StateApproved, invocation.StateExecuting,
		invocation.StateApplied, invocation.StateUncertain, invocation.StateRejected,
		invocation.StateFailed, invocation.StateResultRecorded,
	} {
		found := false
		for _, a := range all {
			if a == s {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("词表成员 %s 不在枚举出口里——出口漏值", s)
		}
	}
}

// TestTerminal 终态判定（走不动了的状态）。
func TestTerminal(t *testing.T) {
	for _, s := range []invocation.State{
		invocation.StateRejected, invocation.StateFailed, invocation.StateResultRecorded,
	} {
		if !invocation.Terminal(s) {
			t.Fatalf("状态 %s 应判终态", s)
		}
	}
	for _, s := range []invocation.State{
		invocation.StatePlanned, invocation.StateApproved, invocation.StateExecuting,
		invocation.StateApplied, invocation.StateUncertain,
	} {
		if invocation.Terminal(s) {
			t.Fatalf("状态 %s 不应判终态", s)
		}
	}
	// 词表外不许冒充终态（那是「放行」的形状）。
	if invocation.Terminal(invocation.State("bogus")) {
		t.Fatal("词表外状态被判终态")
	}
}

// TestUnfinished 未完成判定：applied 也在内（结果还没回填 ⇒ 要回填不是重做）。
func TestUnfinished(t *testing.T) {
	for _, s := range []invocation.State{
		invocation.StatePlanned, invocation.StateApproved, invocation.StateExecuting,
		invocation.StateApplied, invocation.StateUncertain,
	} {
		if !invocation.Unfinished(s) {
			t.Fatalf("状态 %s 应判未完成", s)
		}
	}
	for _, s := range []invocation.State{
		invocation.StateRejected, invocation.StateFailed, invocation.StateResultRecorded,
	} {
		if invocation.Unfinished(s) {
			t.Fatalf("终态 %s 不应判未完成", s)
		}
	}
}

// TestPredecessors 前驱集与转移表**逐条对账**（反向派生，不许漂）。
//
// 这条出口是存储侧原子推进的地基：宿主拿它拼「WHERE state IN (前驱集)」。
// 若它与转移表对不上，宿主那条 UPDATE 就会放行**非法**转移（或是把合法转移
// 挡掉）⇒ 判据从内核挪到了宿主。
func TestPredecessors(t *testing.T) {
	for from, nexts := range map[invocation.State][]invocation.State{
		invocation.StatePlanned:        {invocation.StateApproved, invocation.StateExecuting, invocation.StateRejected},
		invocation.StateApproved:       {invocation.StateExecuting, invocation.StateRejected},
		invocation.StateExecuting:      {invocation.StateApplied, invocation.StateUncertain, invocation.StateFailed},
		invocation.StateApplied:        {invocation.StateResultRecorded},
		invocation.StateUncertain:      {invocation.StateApplied, invocation.StateExecuting},
		invocation.StateRejected:       nil,
		invocation.StateFailed:         nil,
		invocation.StateResultRecorded: nil,
	} {
		for _, to := range nexts {
			found := false
			for _, p := range invocation.Predecessors(to) {
				if p == from {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("转移 %s → %s 成立，但其前驱集里没有 %s", from, to, from)
			}
			if !invocation.CanTransition(from, to) {
				t.Fatalf("转移 %s → %s 被判非法", from, to)
			}
		}
	}
	// 反向：前驱集里的每个状态都必须真的有那条边。
	for _, to := range invocation.AllStates() {
		for _, p := range invocation.Predecessors(to) {
			if !invocation.CanTransition(p, to) {
				t.Fatalf("前驱集含 %s → %s，但该转移非法", p, to)
			}
		}
	}
	// 词表外目标状态：前驱集为空（存储侧自然匹配不到行 ⇒ 不会误放行）。
	if got := invocation.Predecessors(invocation.State("bogus")); len(got) != 0 {
		t.Fatalf("词表外目标状态的前驱集应为空，got %v", got)
	}
}

// TestRecovery 恢复处置逐条钉住（这是「恢复时该怎么办」的可机判结论）。
func TestRecovery(t *testing.T) {
	cases := []struct {
		state invocation.State
		want  invocation.RecoveryAction
	}{
		{invocation.StatePlanned, invocation.ActionExecute},
		{invocation.StateApproved, invocation.ActionExecute},
		{invocation.StateExecuting, invocation.ActionReconcile},
		{invocation.StateUncertain, invocation.ActionReconcile},
		{invocation.StateApplied, invocation.ActionRecord},
		{invocation.StateRejected, invocation.ActionNone},
		{invocation.StateFailed, invocation.ActionNone},
		{invocation.StateResultRecorded, invocation.ActionNone},
	}
	for _, c := range cases {
		got := invocation.Recovery(invocation.Entry{State: c.state})
		if got != c.want {
			t.Fatalf("状态 %s 的恢复处置应为 %s，got %s", c.state, c.want, got)
		}
	}
	// 词表外不许当「已完成」放行 ⇒ 显式对账。
	if got := invocation.Recovery(invocation.Entry{State: invocation.State("bogus")}); got != invocation.ActionReconcile {
		t.Fatalf("词表外状态的处置应为对账，got %s", got)
	}
}

// TestRecoveryActionVocabulary 处置词表封闭且出口与谓词同源。
func TestRecoveryActionVocabulary(t *testing.T) {
	all := invocation.AllRecoveryActions()
	if len(all) != 4 {
		t.Fatalf("处置词表应为 4 值，got %d（%v）", len(all), all)
	}
	for _, a := range all {
		if !invocation.KnownRecoveryAction(a) {
			t.Fatalf("枚举出口给出的处置 %s 不被判已知——出口与词表分叉了", a)
		}
	}
	for _, a := range []invocation.RecoveryAction{
		invocation.ActionExecute, invocation.ActionReconcile,
		invocation.ActionRecord, invocation.ActionNone,
	} {
		if !invocation.KnownRecoveryAction(a) {
			t.Fatalf("词表成员 %s 不被判已知", a)
		}
	}
	if invocation.KnownRecoveryAction(invocation.RecoveryAction("bogus")) {
		t.Fatal("词表外处置被判已知")
	}
}

// TestDigest 摘要确定性（同参数同摘要，不同参数不同摘要）。
func TestDigest(t *testing.T) {
	// ⚠ 两次调用先落变量再比：staticcheck SA4000 会把「比较两侧是同形
	// 表达式」判成恒等比较（它不看函数返回值）⇒ 直接比会判红。
	same1 := invocation.Digest([]byte("{\"k\":1}"))
	same2 := invocation.Digest([]byte("{\"k\":1}"))
	if same1 != same2 {
		t.Fatal("同参数摘要应相同")
	}
	if invocation.Digest([]byte("{\"k\":1}")) == invocation.Digest([]byte("{\"k\":2}")) {
		t.Fatal("不同参数摘要应不同")
	}
}

// predecessorStore 用本包导出的 invocation.Predecessors 驱动转移的参考实现
// （与宿主 SQL 侧「WHERE state IN (Predecessors(to))」同路径，issue #607）。
type predecessorStore struct {
	mu   sync.Mutex
	rows map[string]invocation.Entry
	seq  uint64
}

func (s *predecessorStore) Plan(_ context.Context, e invocation.Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := e.SessionID + "\x00" + e.CallID
	if prev, ok := s.rows[k]; ok {
		if prev.Tool != e.Tool || prev.ArgsDigest != e.ArgsDigest {
			return invocation.ErrIdentityConflict
		}
		return nil
	}
	s.seq++
	e.Seq = s.seq
	s.rows[k] = e
	return nil
}

func (s *predecessorStore) Get(_ context.Context, sessionID, callID string) (invocation.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.rows[sessionID+"\x00"+callID]
	if !ok {
		return invocation.Entry{}, invocation.ErrNotFound
	}
	return e, nil
}

func (s *predecessorStore) List(_ context.Context, sessionID string) ([]invocation.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []invocation.Entry
	for _, e := range s.rows {
		if e.SessionID == sessionID {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b invocation.Entry) int { return cmp.Compare(a.Seq, b.Seq) })
	return out, nil
}

func (s *predecessorStore) Advance(_ context.Context, sessionID, callID string, to invocation.State, u invocation.Update) (invocation.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := sessionID + "\x00" + callID
	cur, ok := s.rows[k]
	if !ok {
		return invocation.Entry{}, invocation.ErrNotFound
	}
	if !invocation.Known(to) {
		return invocation.Entry{}, invocation.ErrIllegalTransition
	}
	if cur.State == to {
		return cur, nil
	}
	if !slices.Contains(invocation.Predecessors(to), cur.State) {
		return invocation.Entry{}, invocation.ErrIllegalTransition
	}
	cur.State = to
	if len(u.Result) > 0 {
		cur.Result = u.Result
	}
	if u.Reason != "" {
		cur.Reason = u.Reason
	}
	s.rows[k] = cur
	return cur, nil
}

// TestConformancePredecessorsStore 宿主接入（issue #607）：把 invocationtest
// 共享契约套件对到本包 Predecessors 驱动的实现上，验「契约 ↔ 本包出口」整条链。
func TestConformancePredecessorsStore(t *testing.T) {
	invocationtest.Run(t, func(*testing.T) invocation.Store {
		return &predecessorStore{rows: map[string]invocation.Entry{}}
	})
}

// TestUnknownStateSentinelDistinct #691：「读不懂」与「迁移写错」是两个哨兵。
//
// 压成同一条的后果是宿主照错误方向排查：真因往往是写库口径错 / 跨版本
// schema / 写截断，去查推进代码是白查（issue #325 的口径）。
func TestUnknownStateSentinelDistinct(t *testing.T) {
	if invocation.ErrUnknownState == nil || invocation.ErrIllegalTransition == nil {
		t.Fatal("两个哨兵都必须存在")
	}
	if errors.Is(invocation.ErrUnknownState, invocation.ErrIllegalTransition) ||
		errors.Is(invocation.ErrIllegalTransition, invocation.ErrUnknownState) {
		t.Fatal("「读不懂」与「迁移写错」不得共用同一个哨兵")
	}
}

// unknownStateStore 读到词表外状态时报 ErrUnknownState 的最小存储实现。
type unknownStateStore struct {
	cur invocation.State
}

func (s *unknownStateStore) Plan(context.Context, invocation.Entry) error { return nil }

func (s *unknownStateStore) Get(context.Context, string, string) (invocation.Entry, error) {
	return invocation.Entry{State: s.cur}, nil
}

func (s *unknownStateStore) List(context.Context, string) ([]invocation.Entry, error) {
	return nil, nil
}

func (s *unknownStateStore) Advance(_ context.Context, _, _ string, to invocation.State, _ invocation.Update) (invocation.Entry, error) {
	if !to.Valid() {
		return invocation.Entry{}, invocation.ErrUnknownState
	}
	s.cur = to
	return invocation.Entry{State: to}, nil
}

// TestStoreUnknownStateSentinel #691：存储侧遇到词表外状态时报 ErrUnknownState。
func TestStoreUnknownStateSentinel(t *testing.T) {
	st := &unknownStateStore{cur: invocation.State("bogus")}
	_, err := st.Advance(context.Background(), "s1", "c1", invocation.State("also-bogus"), invocation.Update{})
	if !errors.Is(err, invocation.ErrUnknownState) {
		t.Fatalf("词表外目标态应报 ErrUnknownState，实得 %v", err)
	}
	if errors.Is(err, invocation.ErrIllegalTransition) {
		t.Fatalf("词表外目标态不得压成 ErrIllegalTransition：%v", err)
	}
}
