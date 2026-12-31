package feishu

import (
	"strings"
	"testing"

	"github.com/chenhg5/cc-connect/core"
)

func TestSpaceBoldMarkers(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"closing after punctuation", "**需要你做的：**看这条消息", "**需要你做的：** 看这条消息"},
		{"opening before punctuation", "请回**「正常」**就行", "请回 **「正常」** 就行"},
		{"two spans", "**甲：**一，**乙：**二", "**甲：** 一，**乙：** 二"},
		{"bold code", "用**`x`**吧", "用 **`x`** 吧"},
		{"end of line", "**目录：**\n- a", "**目录：**\n- a"},
		{"already spaced", "**结论：** 正常", "**结论：** 正常"},
		{"plain bold", "这是**重点**内容", "这是**重点**内容"},
		{"punctuation outside", "**结论**：正常", "**结论**：正常"},
		{"inline code", "`**a：**b`", "`**a：**b`"},
		{"code fence", "```\n**a：**b\n```\n**a：**b", "```\n**a：**b\n```\n**a：** b"},
		{"globs", "**/*.go 和 **/*.ts", "**/*.go 和 **/*.ts"},
		{"unclosed", "**结论：正常", "**结论：正常"},
		{"trailing backslash", "**a：**b\\", "**a：** b\\"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := spaceBoldMarkers(tc.in)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if again := spaceBoldMarkers(got); again != got {
				t.Fatalf("second pass changed %q to %q", got, again)
			}
		})
	}
}

func TestRichCardSpacesBoldMarkers(t *testing.T) {
	p := &Platform{}
	got := p.BuildRichCard(core.CardStatusDone, "", nil, "**需要你做的：**看这条消息", false, "")
	if !strings.Contains(got, "**需要你做的：** 看这条消息") {
		t.Fatalf("bold marker not spaced: %s", got)
	}
}

func TestReplyCardSpacesBoldMarkers(t *testing.T) {
	if got := buildCardJSON("**结论：**正常"); !strings.Contains(got, "**结论：** 正常") {
		t.Fatalf("bold marker not spaced: %s", got)
	}
}

func TestToolTextKeepsAsterisks(t *testing.T) {
	const text = "echo **a：**b"
	if got := preprocessFeishuMarkdown(text); got != text {
		t.Fatalf("tool text changed: %q", got)
	}
}
