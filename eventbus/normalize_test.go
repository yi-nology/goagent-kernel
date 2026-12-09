package eventbus

import "testing"

// TestNormalize #653：存储落库口径归一的判据钉子。
func TestNormalize(t *testing.T) {
	ev := Event{SessionID: "s1", Type: EventSessionCreated}
	got := Normalize(ev)
	if got.Level != "info" {
		t.Fatalf("Level 缺省应补 info: %q", got.Level)
	}
	if got.Payload == nil || len(got.Payload) != 0 {
		t.Fatalf("Payload nil 应归一为空对象: %v", got.Payload)
	}
	// 不改传入事件（归一在返回值上做）
	if ev.Payload != nil {
		t.Fatal("Normalize 不得改写入参事件的 Payload")
	}
	// 已有值不动
	full := Event{Level: "warn", Payload: map[string]any{"k": "v"}}
	got = Normalize(full)
	if got.Level != "warn" || got.Payload["k"] != "v" {
		t.Fatalf("已有值应原样: %v", got)
	}
}

func TestStepIDArg(t *testing.T) {
	if got := StepIDArg(nil); got != nil {
		t.Fatalf("nil 应转 SQL NULL: %v", got)
	}
	step := uint64(7)
	if got := StepIDArg(&step); got != int64(7) {
		t.Fatalf("应转 int64 绑定形态: %v(%T)", got, got)
	}
}
