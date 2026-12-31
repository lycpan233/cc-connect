package feishu

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chenhg5/cc-connect/core"
	callback "github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
)

const topicSession = "feishu:oc_test_chat:root:om_topic"

func testQuestion(multi bool) core.UserQuestion {
	return core.UserQuestion{Question: "怎么发货？", MultiSelect: multi, Options: []core.UserQuestionOption{
		{Label: "快递（推荐）", Description: "明天到"}, {Label: "自提"}, {Label: "其他"},
	}}
}

func submitEvent(openID, name string, values map[string]any) *callback.CardActionTriggerEvent {
	ev := cardActionEvent(openID, "")
	ev.Event.Action = &callback.CallBackAction{Name: name, FormValue: values}
	return ev
}

func responseJSON(t *testing.T, resp *callback.CardActionTriggerResponse) string {
	t.Helper()
	if resp == nil {
		t.Fatal("no card response")
	}
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRenderQuestionCard(t *testing.T) {
	render := func(multi bool) string {
		b, err := json.Marshal(renderQuestionCard(core.QuestionCard{Title: "🙋 发货", Note: "库存够。", Question: testQuestion(multi)}, topicSession, "askq_submit_x"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	single := render(false)
	for want, n := range map[string]int{`"schema":"2.0"`: 1, `"tag":"interactive_container"`: 2, `"border_color":"blue"`: 1, `"tag":"input"`: 1, `"action":"askq:0:2"`: 1, "库存够。": 1, "其他": 0, `"tag":"checker"`: 0} {
		if got := strings.Count(single, want); got != n {
			t.Errorf("single: %s appears %d times, want %d", want, got, n)
		}
	}
	multi := render(true)
	if strings.Count(multi, `"checked":true`) != 1 || strings.Count(multi, `"tag":"checker"`) != 2 || strings.Contains(multi, "interactive_container") || !strings.Contains(multi, `"tag":"input"`) {
		t.Errorf("multi-select must use checkboxes and an input: %s", multi)
	}
}

func TestQuestionCardCheckerTextStaysOnOneLine(t *testing.T) {
	q := core.UserQuestion{MultiSelect: true, Options: []core.UserQuestionOption{{Label: "a_b*", Description: "x\n<y>"}}}
	card := renderQuestionCard(core.QuestionCard{Question: q}, "", "askq_submit_x")
	form := card["body"].(map[string]any)["elements"].([]map[string]any)[1]["elements"].([]map[string]any)
	got := form[0]["text"].(map[string]any)["content"]
	if want := "a&#95;b&#42;  <font color='grey'>x &lt;y&gt;</font>"; got != want {
		t.Fatalf("checker text = %q, want %q", got, want)
	}
}

func TestQuestionCardSubmit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		multi   bool
		values  map[string]any
		content string
		shown   string
	}{
		{"text", false, map[string]any{"askq_text": " 发顺丰 "}, "发顺丰", "→ 发顺丰"},
		{"empty picks recommended", false, map[string]any{"askq_text": " "}, "1", "→ 快递（推荐）"},
		{"choices", true, map[string]any{"askq_option_2": true, "askq_option_1": true, "askq_text": ""}, "1,2", "→ 快递（推荐）, 自提"},
		{"choices and text", true, map[string]any{"askq_option_2": true, "askq_option_1": false, "askq_text": "下午取"}, "自提\n下午取", `→ 自提\n下午取`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ip, ch := newAllowFromTestPlatform(t, "ou_me")
			ip.questionForms.Store("askq_submit_x", questionForm{sessionKey: topicSession, question: testQuestion(tc.multi)})
			resp, err := ip.onCardAction(submitEvent("ou_me", "askq_submit_x", tc.values))
			if err != nil {
				t.Fatal(err)
			}
			msg := waitAnyMessage(t, ch, 2*time.Second, tc.name)
			if msg.Content != tc.content || msg.SessionKey != topicSession || !msg.CardAnswerRendered {
				t.Fatalf("message = %+v", msg)
			}
			if got := responseJSON(t, resp); !strings.Contains(got, tc.shown) || !strings.Contains(got, `"schema":"2.0"`) {
				t.Fatalf("answered card = %s", got)
			}
		})
	}
}

func TestQuestionCardSubmit_Rejected(t *testing.T) {
	ip, ch := newAllowFromTestPlatform(t, "ou_me")
	ip.questionForms.Store("askq_submit_x", questionForm{sessionKey: topicSession, question: testQuestion(true)})
	values := map[string]any{"askq_option_1": true}

	if resp, _ := ip.onCardAction(submitEvent("ou_attacker", "askq_submit_x", values)); resp != nil {
		t.Fatalf("unauthorized submit got a response: %+v", resp)
	}
	if resp, _ := ip.onCardAction(submitEvent("ou_me", "askq_submit_x", map[string]any{"askq_text": "  "})); resp == nil || resp.Toast == nil || resp.Card != nil {
		t.Fatalf("empty submit must only show a toast: %+v", resp)
	}
	if resp, _ := ip.onCardAction(submitEvent("ou_me", "askq_submit_gone", values)); resp == nil || resp.Toast == nil || resp.Card != nil {
		t.Fatalf("unknown form must only show a toast: %+v", resp)
	}
	waitNoMessage(t, ch, 200*time.Millisecond, "rejected submits")

	// The form is still usable after the rejected attempts.
	if _, err := ip.onCardAction(submitEvent("ou_me", "askq_submit_x", values)); err != nil {
		t.Fatal(err)
	}
	if msg := waitAnyMessage(t, ch, 2*time.Second, "retry"); msg.Content != "1" {
		t.Fatalf("content = %q", msg.Content)
	}
}

func TestQuestionCardOptionClickKeepsSchema(t *testing.T) {
	ip, ch := newAllowFromTestPlatform(t, "ou_me")
	ev := cardActionEvent("ou_me", "askq:0:2")
	ev.Event.Action.Value["session_key"] = topicSession
	ev.Event.Action.Value["askq_label"] = "自提"
	ev.Event.Action.Value["askq_schema"] = "2.0"
	resp, err := ip.onCardAction(ev)
	if err != nil {
		t.Fatal(err)
	}
	if msg := waitAnyMessage(t, ch, 2*time.Second, "click"); msg.Content != "askq:0:2" || msg.SessionKey != topicSession {
		t.Fatalf("message = %+v", msg)
	}
	if got := responseJSON(t, resp); !strings.Contains(got, `"schema":"2.0"`) || !strings.Contains(got, "→ 自提") {
		t.Fatalf("answered card = %s", got)
	}
}

func TestQuestionFormAnswer_NothingToDefaultTo(t *testing.T) {
	plain := core.UserQuestion{Options: []core.UserQuestionOption{{Label: "A"}, {Label: "B"}}}
	for name, q := range map[string]core.UserQuestion{"no recommendation": plain, "all unchecked": testQuestion(true)} {
		if content, shown := questionFormAnswer(q, map[string]any{"askq_option_1": false}); content != "" || shown != "" {
			t.Errorf("%s: got %q / %q, want nothing", name, content, shown)
		}
	}
}
