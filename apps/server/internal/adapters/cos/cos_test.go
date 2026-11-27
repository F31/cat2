package cos

import (
	"context"
	"strings"
	"testing"
)

func TestPresignAndURL(t *testing.T) {
	c := New("bucket-1250000000", "ap-guangzhou", "", "AKID", "SECRET")
	u, err := c.PresignUpload(context.Background(), "", "purpose/123.png", "image/png", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"q-sign-algorithm=sha1", "q-ak=AKID", "q-signature="} {
		if !strings.Contains(u, want) {
			t.Fatalf("预签名 URL 缺少 %s: %s", want, u)
		}
	}
	if got, _ := c.URL(context.Background(), "", "a/b.png", ""); got != "https://bucket-1250000000.cos.ap-guangzhou.myqcloud.com/a/b.png" {
		t.Fatalf("URL 错误: %s", got)
	}
}
