package watchdog

import (
	"testing"
	"time"

	"github.com/oekit/pkg/timex/clocktest"

	"github.com/yi-nology/goagent-kernel/eventbus"
)

// TestClockSeamDrivesIdleAndTurnSweepWithoutSleep 用 oekit/pkg/timex/clocktest.FakeClock
// 确定性验证 Config.Now 时钟接缝同时驱动工具调用空闲清扫（openIdleTTL）与
// 开放轮括号泄漏清扫（OpenTTL），全程零 sleep。
func TestClockSeamDrivesIdleAndTurnSweepWithoutSleep(t *testing.T) {
	clk := clocktest.NewFakeClock(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))

	type captured struct {
		typ    string
		reason string
		sid    string
	}
	var alerts []captured
	w := NewWithConfig(func(sid, _ string, _ *uint64, typ, _ string, payload map[string]any) {
		reason, _ := payload["reason"].(string)
		alerts = append(alerts, captured{typ: typ, reason: reason, sid: sid})
	}, Config{
		OpenTTL:    30 * time.Minute,
		SweepEvery: 5 * time.Minute,
		Now:        clk.Now,
	})

	// T=0：打开一个轮括号并登记一次未配对工具调用。
	w.observe(eventbus.Event{SessionID: "s-leak", CaseID: "c-1", Type: eventbus.EventTurnStarted})
	w.observe(eventbus.Event{
		SessionID: "s-leak",
		Type:      eventbus.EventToolCall,
		Payload:   map[string]any{"call_id": "call-1", "tool": "probe"},
	})

	// T=+20m：未到 OpenTTL（30m）也未到 openIdleTTL（2h）——触发清扫不应有任何提示事件。
	clk.Advance(20 * time.Minute)
	w.observe(eventbus.Event{SessionID: "s-tick", Type: eventbus.EventTurnStarted})
	if len(alerts) != 0 {
		t.Fatalf("未超 TTL 时不应触发事件，实得 %+v", alerts)
	}

	// T=+35m：越过 OpenTTL（30m），未到 openIdleTTL（2h）——应仅报 turn_open_leak。
	clk.Advance(15 * time.Minute)
	w.observe(eventbus.Event{SessionID: "s-tick2", Type: eventbus.EventTurnStarted})
	if len(alerts) != 1 || alerts[0].reason != ReasonTurnOpenLeak || alerts[0].sid != "s-leak" {
		t.Fatalf("T=+35m 应仅报 s-leak 的 turn_open_leak，实得 %+v", alerts)
	}

	// T=+2h10m：越过 openIdleTTL（2h）——应报 declared_not_executed 并清理 s-leak 配对表。
	clk.Advance(95 * time.Minute)
	w.observe(eventbus.Event{SessionID: "s-tick3", Type: eventbus.EventTurnStarted})
	foundToolLeak := false
	for _, a := range alerts {
		if a.sid == "s-leak" && a.reason == ReasonDeclaredNotExecuted {
			foundToolLeak = true
			break
		}
	}
	if !foundToolLeak {
		t.Fatalf("T=+2h10m 应报 s-leak 的 declared_not_executed，实得 %+v", alerts)
	}
}
