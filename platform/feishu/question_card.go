package feishu

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/chenhg5/cc-connect/core"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

const (
	questionSubmitPrefix = "askq_submit_"
	questionOptionPrefix = "askq_option_"
	questionInputName    = "askq_text"
)

// questionForm is what a submitted form needs to be turned into an answer. A
// form submission only reliably carries the button name, so the rest is kept
// here. Losing it on restart is fine: the waiting question is lost as well.
type questionForm struct {
	sessionKey string
	question   core.UserQuestion
	index      int
}

var _ core.QuestionCardSender = (*interactivePlatform)(nil)

// SendQuestionCard implements core.QuestionCardSender.
func (p *interactivePlatform) SendQuestionCard(ctx context.Context, rctx any, card core.QuestionCard) error {
	rc, ok := rctx.(replyContext)
	if !ok {
		return fmt.Errorf("%s: invalid reply context type %T", p.tag(), rctx)
	}
	if rc.chatID == "" {
		return fmt.Errorf("%s: chatID is empty, cannot send question card", p.tag())
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Errorf("%s: question card token: %w", p.tag(), err)
	}
	submitName := questionSubmitPrefix + hex.EncodeToString(raw[:])
	body, err := json.Marshal(renderQuestionCard(card, rc.sessionKey, submitName))
	if err != nil {
		return fmt.Errorf("%s: marshal question card: %w", p.tag(), err)
	}
	p.questionForms.Store(submitName, questionForm{sessionKey: rc.sessionKey, question: card.Question, index: card.Index})
	if !p.noReplyToTrigger && p.shouldReplyInThread(rc) && p.shouldUseThreadOrReplyAPI(rc) {
		err = p.replyMessage(ctx, rc, larkim.MsgTypeInteractive, string(body))
	} else {
		err = p.createMessage(ctx, rc.chatID, rc.receiveIDType, larkim.MsgTypeInteractive, string(body), "send question card")
	}
	if err != nil {
		p.questionForms.Delete(submitName)
	}
	return err
}

var larkMDEscaper = strings.NewReplacer(
	"&", "&amp;", "<", "&lt;", ">", "&gt;", "*", "&#42;", "_", "&#95;",
	"~", "&#126;", "`", "&#96;", "[", "&#91;", "]", "&#93;", "\r\n", " ", "\n", " ",
)

// escapeLarkMD keeps option wording literal, and on one line, in lark_md.
func escapeLarkMD(s string) string { return larkMDEscaper.Replace(s) }

func renderQuestionCard(card core.QuestionCard, sessionKey, submitName string) map[string]any {
	q := card.Question
	var elements, form []map[string]any
	if card.Note != "" {
		elements = append(elements,
			map[string]any{"tag": "markdown", "content": sanitizeCardMarkdownForCard(card.Note)},
			map[string]any{"tag": "hr"})
	}
	elements = append(elements, map[string]any{"tag": "markdown", "content": "**" + sanitizeCardMarkdownForCard(q.Question) + "**"})

	for i, opt := range q.Options {
		if opt.IsCustomAnswer() {
			continue // the text input below is this option
		}
		if q.MultiSelect {
			text := escapeLarkMD(opt.Label)
			if opt.Description != "" {
				text += "  <font color='grey'>" + escapeLarkMD(opt.Description) + "</font>"
			}
			form = append(form, map[string]any{
				"tag": "checker", "name": questionOptionPrefix + strconv.Itoa(i+1), "checked": opt.IsRecommended(),
				"text": map[string]any{"tag": "lark_md", "content": text},
			})
			continue
		}
		border := "grey"
		if opt.IsRecommended() {
			border = "blue"
		}
		content := []map[string]any{{"tag": "div", "text": plainText(opt.Label)}}
		if opt.Description != "" {
			desc := plainText(opt.Description)
			desc["text_size"], desc["text_color"] = "notation", "grey"
			content = append(content, map[string]any{"tag": "div", "text": desc})
		}
		// A full-width block instead of a button: long labels wrap.
		elements = append(elements, map[string]any{
			"tag": "interactive_container", "width": "fill",
			"has_border": true, "border_color": border, "corner_radius": "8px", "padding": "8px 12px 8px 12px",
			"behaviors": []map[string]any{{"type": "callback", "value": map[string]any{
				"action":        fmt.Sprintf("askq:%d:%d", card.Index, i+1),
				"session_key":   sessionKey,
				"askq_label":    opt.Label,
				"askq_question": q.Question,
				"askq_schema":   "2.0",
			}}},
			"elements": content,
		})
	}

	form = append(form,
		map[string]any{
			"tag": "input", "name": questionInputName, "input_type": "multiline_text",
			"rows": 2, "auto_resize": true, "max_length": 1000, "width": "fill",
			"label": plainText(card.InputLabel), "label_position": "top",
			"placeholder": plainText(card.InputPlaceholder),
		},
		map[string]any{
			"tag": "button", "name": submitName, "form_action_type": "submit",
			"type": "primary_filled", "text": plainText(card.SubmitText),
		})
	elements = append(elements, map[string]any{"tag": "form", "name": "askq_form", "elements": form})
	return questionCardV2(card.Title, "blue", elements)
}

// renderAnsweredQuestion replaces a question card once it is answered. Feishu
// does not let a schema 2.0 card be updated to the older schema.
func renderAnsweredQuestion(title, question, answer string) map[string]any {
	return questionCardV2(title, "green", []map[string]any{
		{"tag": "markdown", "content": sanitizeCardMarkdownForCard(question)},
		{"tag": "div", "text": plainText("→ " + answer)},
	})
}

func questionCardV2(title, color string, elements []map[string]any) map[string]any {
	return map[string]any{
		"schema": "2.0",
		"config": map[string]any{"update_multi": true, "enable_forward": false},
		"header": map[string]any{"title": plainText(title), "template": color},
		"body":   map[string]any{"elements": elements},
	}
}

// questionFormAnswer turns a submitted form into the message for the engine
// and the wording shown on the answered card. Submitting a single choice
// without typing picks the recommended option; recommended checkboxes start
// checked, so there an empty form is a deliberate one. Both results are empty
// when there is nothing to answer with.
func questionFormAnswer(q core.UserQuestion, values map[string]any) (content, shown string) {
	text, _ := values[questionInputName].(string)
	text = strings.TrimSpace(text)
	var picked []int
	for name, v := range values {
		n, err := strconv.Atoi(strings.TrimPrefix(name, questionOptionPrefix))
		if checked, _ := v.(bool); err == nil && checked && strings.HasPrefix(name, questionOptionPrefix) && n >= 1 && n <= len(q.Options) {
			picked = append(picked, n)
		}
	}
	if len(picked) == 0 && text == "" && !q.MultiSelect {
		if n := q.RecommendedOption(); n > 0 {
			picked = []int{n}
		}
	}
	if len(picked) == 0 {
		return text, text
	}
	sort.Ints(picked)
	numbers, labels := make([]string, len(picked)), make([]string, len(picked))
	for i, n := range picked {
		numbers[i], labels[i] = strconv.Itoa(n), q.Options[n-1].Label
	}
	shown = strings.Join(labels, ", ")
	if text != "" {
		shown += "\n" + text
		return shown, shown
	}
	return strings.Join(numbers, ","), shown
}
