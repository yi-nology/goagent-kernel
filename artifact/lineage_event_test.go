package artifact

import (
	"strings"
	"testing"
)

func TestProducerValidate(t *testing.T) {
	if err := (Producer{ExecutionID: "e-1", AttemptID: 1}).Validate(); err != nil {
		t.Fatalf("合法生产者被拒：%v", err)
	}
	for _, p := range []Producer{{}, {ExecutionID: "e-1"}, {AttemptID: 1}} {
		if err := p.Validate(); err == nil {
			t.Errorf("%+v 被放行", p)
		}
	}
}

func TestLineageValidate(t *testing.T) {
	l := Lineage{
		Artifact: NewRef("a-1", []byte("out")),
		Producer: Producer{ExecutionID: "e-1", AttemptID: 2},
		Inputs:   []Ref{NewRef("in-1", []byte("in1")), NewRef("in-2", []byte("in2"))},
	}
	if err := l.Validate(); err != nil {
		t.Fatalf("合法血缘被拒：%v", err)
	}
	if got := l.InputIDs(); len(got) != 2 || got[0] != "in-1" || got[1] != "in-2" {
		t.Fatalf("InputIDs = %v", got)
	}
	// 根产物没有输入是合法形态。
	root := Lineage{Artifact: NewRef("a-1", []byte("out")), Producer: Producer{ExecutionID: "e-1", AttemptID: 1}}
	if err := root.Validate(); err != nil {
		t.Fatalf("根产物被拒：%v", err)
	}
	bad := []Lineage{
		{Producer: Producer{ExecutionID: "e-1", AttemptID: 1}},
		{Artifact: NewRef("a-1", []byte("out"))},
		{Artifact: NewRef("a-1", []byte("out")), Producer: Producer{ExecutionID: "e-1", AttemptID: 1},
			Inputs: []Ref{{}}},
		{Artifact: NewRef("a-1", []byte("out")), Producer: Producer{ExecutionID: "e-1", AttemptID: 1},
			Inputs: []Ref{NewRef("in-1", []byte("x")), NewRef("in-1", []byte("x"))}},
	}
	for _, l := range bad {
		if err := l.Validate(); err == nil {
			t.Errorf("%+v 被放行", l)
		}
	}
}

func TestRegisteredEvent(t *testing.T) {
	ref := NewRef("a-1", []byte("content"))
	e, err := NewRegisteredEvent(ref, "report", "title", 3, "text/plain", 7)
	if err != nil {
		t.Fatalf("构造事件失败：%v", err)
	}
	if err := e.Validate(); err != nil {
		t.Fatalf("合法事件被拒：%v", err)
	}
	if !strings.HasPrefix(e.Digest, AlgorithmSHA256+":") {
		t.Fatalf("事件摘要 = %q", e.Digest)
	}
	payload := e.Payload()
	for _, k := range []string{"artifact_id", "kind", "title", "seq", "mime", "size", "digest"} {
		if _, ok := payload[k]; !ok {
			t.Errorf("payload 缺键 %q", k)
		}
	}
	// 旧生产者不带 digest：Validate 仍通过，Payload 不带 digest 键。
	e.Digest = ""
	if err := e.Validate(); err != nil {
		t.Fatalf("空摘要（旧生产者）被拒：%v", err)
	}
	if _, ok := e.Payload()["digest"]; ok {
		t.Fatal("空摘要不应产生 digest 键")
	}
}

func TestRegisteredEventRejectsBad(t *testing.T) {
	bad := []RegisteredEvent{
		{},
		{ArtifactID: "a", Seq: -1},
		{ArtifactID: "a", Size: -1},
		{ArtifactID: "a", Digest: "not-a-digest"},
	}
	for _, e := range bad {
		if err := e.Validate(); err == nil {
			t.Errorf("%+v 被放行", e)
		}
	}
	if _, err := NewRegisteredEvent(Ref{}, "", "", 0, "", 0); err == nil {
		t.Fatal("非法引用被构造成功")
	}
}
