package core

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
)

// QuestionCard is one AskUserQuestion question, ready for a platform that can
// render selectable options together with a text input.
type QuestionCard struct {
	Title    string
	Note     string // what the agent wrote right before asking; may be empty
	Question UserQuestion
	Index    int // 0-based position of the question in the request

	InputLabel       string
	InputPlaceholder string
	SubmitText       string
}

// QuestionCardSender is implemented by platforms that can render a
// QuestionCard. Answers come back as ordinary messages: "askq:<index>:<n>" for
// an option click, option numbers or free text for a submitted form.
type QuestionCardSender interface {
	SendQuestionCard(ctx context.Context, replyCtx any, card QuestionCard) error
}

// IsCustomAnswer reports whether the option only stands for "type your own".
func (o UserQuestionOption) IsCustomAnswer() bool { return isCustomAnswerOption(o) }

// IsRecommended reports whether the agent marked the option as its suggestion.
func (o UserQuestionOption) IsRecommended() bool {
	label := strings.ToLower(o.Label)
	return strings.Contains(label, "recommended") || strings.Contains(label, "推荐") || strings.Contains(label, "推薦")
}

// RecommendedOption returns the 1-based number of the first recommended
// option, or 0 when there is none.
func (q UserQuestion) RecommendedOption() int {
	for i, o := range q.Options {
		if o.IsRecommended() && !o.IsCustomAnswer() {
			return i + 1
		}
	}
	return 0
}

// sendQuestionCard reports whether the question was delivered as a
// QuestionCard. On false the caller falls back to the regular prompt.
func (e *Engine) sendQuestionCard(p Platform, replyCtx any, questions []UserQuestion, qIdx int, note string) bool {
	if e.display.CardMode != "final" || qIdx < 0 || qIdx >= len(questions) {
		return false
	}
	sender, ok := p.(QuestionCardSender)
	if !ok {
		return false
	}
	q := questions[qIdx]
	title := "🙋 " + strings.TrimSpace(q.Header)
	if strings.TrimSpace(q.Header) == "" {
		title = e.i18n.T(MsgFinalCardNeedsYou)
	}
	if len(questions) > 1 {
		title += fmt.Sprintf(" (%d/%d)", qIdx+1, len(questions))
	}
	label := MsgQuestionCardInput
	if q.MultiSelect {
		label = MsgQuestionCardInputMulti
	}
	placeholder := MsgQuestionCardPlaceholder
	if !q.MultiSelect && q.RecommendedOption() > 0 {
		placeholder = MsgQuestionCardUseDefault
	}
	if err := e.waitOutgoing(p); err != nil {
		slog.Warn("question card: outgoing wait cancelled", "platform", p.Name(), "error", err)
		return false
	}
	err := sender.SendQuestionCard(e.ctx, replyCtx, QuestionCard{
		Title: title, Note: note, Question: q, Index: qIdx,
		InputLabel:       e.i18n.T(label),
		InputPlaceholder: e.i18n.T(placeholder),
		SubmitText:       e.i18n.T(MsgQuestionCardSubmit),
	})
	if err != nil {
		slog.Warn("question card: send failed, using the regular prompt", "platform", p.Name(), "error", err)
		return false
	}
	return true
}
