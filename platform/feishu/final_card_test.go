package feishu

import (
	"strings"
	"testing"

	"github.com/chenhg5/cc-connect/core"
)

func TestBuildRichCardTitle(t *testing.T) {
	p := &Platform{}
	if got := p.BuildRichCard(core.CardStatusDone, "✅ 已完成", nil, "body", false, ""); !strings.Contains(got, `"content":"✅ 已完成"`) || !strings.Contains(got, `"template":"green"`) {
		t.Fatalf("custom title not rendered: %s", got)
	}
	if got := p.BuildRichCard(core.CardStatusDone, "", nil, "body", false, ""); !strings.Contains(got, `"content":"Done"`) {
		t.Fatalf("default title changed: %s", got)
	}
}
