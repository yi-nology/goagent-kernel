package artifact

import (
	"strings"
	"testing"

	"github.com/oekit/pkg/errors"
)

func TestDigestValidate(t *testing.T) {
	d := NewDigest([]byte("hello"))
	if d.Algorithm != AlgorithmSHA256 {
		t.Fatalf("算法 = %q", d.Algorithm)
	}
	// sha256("hello") 的已知值：算法/编码口径漂了这里会红。
	if d.Value != "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" {
		t.Fatalf("摘要值 = %q", d.Value)
	}
	if !d.Valid() || d.String() != AlgorithmSHA256+":"+d.Value {
		t.Fatalf("Valid/String 不一致：%v %q", d.Valid(), d.String())
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("合法摘要被拒：%v", err)
	}

	bad := []Digest{
		{},
		{Algorithm: AlgorithmSHA256},
		{Algorithm: "md5", Value: d.Value},
		{Algorithm: AlgorithmSHA256, Value: strings.ToUpper(d.Value)},
		{Algorithm: AlgorithmSHA256, Value: "xyz"},
		{Algorithm: AlgorithmSHA256, Value: strings.Repeat("0", 63)},
	}
	for _, b := range bad {
		if b.Valid() {
			t.Errorf("%+v 被判合法", b)
		}
		if err := b.Validate(); err == nil {
			t.Errorf("%+v Validate 放行", b)
		}
	}
}

func TestDigestParseAndEqual(t *testing.T) {
	d := NewDigest(nil)
	parsed, err := ParseDigest(d.String())
	if err != nil || !parsed.Equal(d) {
		t.Fatalf("解析失败：%+v / %v", parsed, err)
	}
	for _, s := range []string{"", "sha256", "sha256:", "md5:" + d.Value, "sha256:" + strings.ToUpper(d.Value)} {
		if _, err := ParseDigest(s); err == nil {
			t.Errorf("%q 被解析成功", s)
		}
	}
	if d.Equal(Digest{Algorithm: AlgorithmSHA256, Value: strings.Repeat("0", 64)}) {
		t.Fatal("不同摘要被判相等")
	}
}

func TestCheckContent(t *testing.T) {
	ref := NewRef("a-1", []byte("content"))
	if err := CheckContent(ref, []byte("content")); err != nil {
		t.Fatalf("一致内容被拒：%v", err)
	}
	err := CheckContent(ref, []byte("tampered"))
	if !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("不一致内容必须报 ErrDigestMismatch，实得 %v", err)
	}
	if err := CheckContent(Ref{}, []byte("x")); err == nil {
		t.Fatal("非法引用被放行")
	}
}

func TestCheckCurrent(t *testing.T) {
	cur := NewRef("a-1", []byte("v1"))
	if err := CheckCurrent(cur, cur); err != nil {
		t.Fatalf("同一版必须幂等通过：%v", err)
	}
	if err := CheckCurrent(cur, NewRef("a-2", []byte("v1"))); !errors.Is(err, ErrRefMismatch) {
		t.Fatalf("ID 不同必须报 ErrRefMismatch，实得 %v", err)
	}
	if err := CheckCurrent(cur, NewRef("a-1", []byte("v2"))); !errors.Is(err, ErrStaleRef) {
		t.Fatalf("旧摘要必须报 ErrStaleRef，实得 %v", err)
	}
	var zero Ref
	if err := CheckCurrent(zero, cur); err == nil {
		t.Fatal("当前引用非法必须报错")
	}
	if err := CheckCurrent(cur, zero); err == nil {
		t.Fatal("待校验引用非法必须报错")
	}
}
