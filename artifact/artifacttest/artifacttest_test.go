package artifacttest

import (
	"context"
	"testing"

	"github.com/yi-nology/goagent-kernel/artifact"
)

func TestMapContract(t *testing.T) {
	contentA := []byte("alpha")
	contentB := []byte("beta")
	resolver := Map{
		"a-1": contentA,
		"b-1": contentB,
	}
	Run(t, resolver,
		Sample{Ref: artifact.NewRef("a-1", contentA), Content: contentA},
		Sample{Ref: artifact.NewRef("b-1", contentB), Content: contentB},
	)
}

// tamperingResolver 返回错误内容（摘要不符）：套件必须判红。
type tamperingResolver struct{}

func (tamperingResolver) Resolve(context.Context, artifact.Ref) ([]byte, error) {
	return []byte("tampered"), nil
}

func TestTamperedContentCaught(t *testing.T) {
	content := []byte("real")
	sample := Sample{Ref: artifact.NewRef("a-1", content), Content: content}
	if err := checkSample(tamperingResolver{}, sample); err == nil {
		t.Fatal("返回被篡改内容的解析器被放行")
	}
}

// permissiveUnknownResolver 对未知引用也返回内容：套件必须判红。
type permissiveUnknownResolver struct{}

func (permissiveUnknownResolver) Resolve(context.Context, artifact.Ref) ([]byte, error) {
	return []byte("anything"), nil
}

func TestUnknownRefCaught(t *testing.T) {
	if err := checkUnknown(permissiveUnknownResolver{}); err == nil {
		t.Fatal("未知引用不报错的解析器被放行")
	}
	if err := checkUnknown(Map{}); err != nil {
		t.Fatalf("fail-closed 的解析器被误判：%v", err)
	}
}

func TestSampleSelfConsistency(t *testing.T) {
	bad := Sample{Ref: artifact.NewRef("a-1", []byte("x")), Content: []byte("y")}
	if err := checkSample(Map{"a-1": []byte("x")}, bad); err == nil {
		t.Fatal("样本自身摘要不符未被判红")
	}
}

func TestMapCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Map{}).Resolve(ctx, artifact.NewRef("a-1", nil)); err == nil {
		t.Fatal("取消的 ctx 必须报错")
	}
}
