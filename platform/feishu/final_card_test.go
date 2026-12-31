package feishu

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chenhg5/cc-connect/core"
	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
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

func TestSendDeliversRenderedCardAsCard(t *testing.T) {
	type sent struct {
		MsgType string `json:"msg_type"`
		Content string `json:"content"`
	}
	got := make(chan sent, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/open-apis/im/v1/messages") {
			var m sent
			if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
				t.Errorf("decode message: %v", err)
			}
			got <- m
		}
		writeJSON(t, w, map[string]any{"code": 0, "msg": "success", "expire": 7200, "tenant_access_token": "t"})
	}))
	defer srv.Close()

	p := &Platform{
		platformName: "feishu", domain: srv.URL, appID: "cli_final_card", appSecret: "secret",
		// Mentions resolve to a tag with double quotes, which would break the card JSON.
		resolveMentions: true, mentionMap: map[string]string{"Bot": "ou_bot"},
		client: lark.NewClient("cli_final_card", "secret", lark.WithOpenBaseUrl(srv.URL), lark.WithHttpClient(srv.Client())),
	}
	card := p.BuildRichCard(core.CardStatusDone, "✅ 已完成", nil, "**汇总**\n\n- 问 @Bot", false, "⏱ 1s")
	for _, rc := range []replyContext{{chatID: "oc_chat"}, {chatID: "oc_chat", messageID: "om_trigger"}} {
		for _, tc := range []struct{ content, msgType string }{
			{card, larkim.MsgTypeInteractive},
			{`{"schema":"x","body":"y"}`, larkim.MsgTypeText},
			{`{"schema": "2.0", "body": broken`, larkim.MsgTypeText},
		} {
			if err := p.Send(context.Background(), rc, tc.content); err != nil {
				t.Fatal(err)
			}
			m := <-got
			if m.MsgType != tc.msgType {
				t.Errorf("reply=%t: sent as %s, want %s: %s", rc.messageID != "", m.MsgType, tc.msgType, m.Content)
			}
			if tc.content == card && m.Content != card {
				t.Errorf("reply=%t: card was altered: %s", rc.messageID != "", m.Content)
			}
		}
	}
}
