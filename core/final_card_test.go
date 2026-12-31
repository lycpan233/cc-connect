package core

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

type finalCardPlatform struct {
	stubRichCardSilentPlatform
}

func (p *finalCardPlatform) BuildRichCard(status CardStatus, title string, steps []ToolStep, markdown string, _ bool, _ string) string {
	return fmt.Sprintf("rich:status=%s title=%q steps=%d body=%q", status, title, len(steps), markdown)
}

func (p *finalCardPlatform) Reply(ctx context.Context, rctx any, content string) error {
	return p.Send(ctx, rctx, content)
}

func runFinalCardTurn(t *testing.T, drive func(s *controllableAgentSession, state *interactiveState)) (*finalCardPlatform, *Session) {
	t.Helper()
	p := &finalCardPlatform{stubRichCardSilentPlatform{stubPlatformEngine: stubPlatformEngine{n: "feishu"}}}
	e := NewEngine("test", &stubAgent{}, []Platform{p}, "", LangChinese)
	// Tool and thinking messages stay on: "final" must hide them by itself.
	e.SetDisplayConfig(DisplayCfg{Mode: "full", CardMode: "final", ThinkingMessages: true, ThinkingMaxLen: 300, ToolMaxLen: 500, ToolMessages: true})
	key := "feishu:final"
	session := e.sessions.GetOrCreateActive(key)
	as := newControllableSession("s-final")
	state := &interactiveState{agentSession: as, platform: p, replyCtx: "ctx"}
	e.interactiveStates[key] = state
	go drive(as, state)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.processInteractiveEvents(state, session, e.sessions, key, "m", time.Now(), nil, nil, state.replyCtx, 0)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("turn did not finish")
	}
	if starts, streams, updates, _ := p.snapshot(); len(starts)+len(streams)+len(updates) != 0 {
		t.Fatalf("final mode must not stream or edit cards: starts=%q streams=%q updates=%q", starts, streams, updates)
	}
	return p, session
}

func TestFinalCardMode_SendsOnlyTheConclusion(t *testing.T) {
	p, session := runFinalCardTurn(t, func(s *controllableAgentSession, _ *interactiveState) {
		s.events <- Event{Type: EventThinking, Content: "hmm"}
		s.events <- Event{Type: EventText, Content: "Let me look. "}
		s.events <- Event{Type: EventToolUse, ToolName: "Bash", ToolInput: "ls"}
		s.events <- Event{Type: EventToolResult, ToolName: "Bash", ToolResult: "ok"}
		s.events <- Event{Type: EventText, Content: "One more check. "}
		s.events <- Event{Type: EventToolUse, ToolName: "Bash", ToolInput: "pwd"}
		s.events <- Event{Type: EventText, Content: "Nine folders."}
		s.events <- Event{Type: EventResult, Content: "Nine folders.", Done: true}
	})
	sent := p.getSent()
	if len(sent) != 2 || sent[0] != "Let me look." || !strings.Contains(sent[1], `title="✅ 已完成" steps=0 body="Nine folders."`) {
		t.Fatalf("want the plan, then one card with only the conclusion, got %q", sent)
	}
	history := session.GetHistory(0)
	if len(history) == 0 || history[len(history)-1].Content != "Let me look. One more check. Nine folders." {
		t.Fatalf("history must keep the whole turn: %#v", history)
	}
}

func TestFinalCardMode_KeepsTextWhenNothingFollowsLastTool(t *testing.T) {
	p, _ := runFinalCardTurn(t, func(s *controllableAgentSession, _ *interactiveState) {
		s.events <- Event{Type: EventText, Content: "Report is ready."}
		s.events <- Event{Type: EventToolUse, ToolName: "Bash", ToolInput: "rm tmp"}
		s.events <- Event{Type: EventResult, Content: "", Done: true}
	})
	if sent := p.getSent(); len(sent) != 2 || !strings.Contains(sent[1], `body="Report is ready."`) {
		t.Fatalf("conclusion before the last tool was lost: %q", sent)
	}
}

func TestFinalCardMode_ExplainsPermissionPromptOnce(t *testing.T) {
	p, _ := runFinalCardTurn(t, func(s *controllableAgentSession, state *interactiveState) {
		s.events <- Event{Type: EventText, Content: "Cleaning up, about a minute."}
		s.events <- Event{Type: EventToolUse, ToolName: "Bash", ToolInput: "ls"}
		s.events <- Event{Type: EventText, Content: "I need to delete the old build."}
		s.events <- Event{Type: EventToolUse, ToolName: "Bash", ToolInput: "rm -r build"}
		for _, id := range []string{"r1", "r2"} {
			s.events <- Event{Type: EventPermissionRequest, RequestID: id, ToolName: "Bash", ToolInput: "rm -r build"}
			for {
				state.mu.Lock()
				pending := state.pending
				state.mu.Unlock()
				if pending != nil && pending.RequestID == id {
					pending.resolve()
					break
				}
				time.Sleep(time.Millisecond)
			}
		}
		s.events <- Event{Type: EventText, Content: "Deleted."}
		s.events <- Event{Type: EventResult, Content: "Deleted.", Done: true}
	})
	all := strings.Join(p.getSent(), "\n")
	if strings.Count(all, "I need to delete the old build.") != 1 || !strings.Contains(all, `title="🙋 需要你确认"`) {
		t.Fatalf("the reason must be delivered exactly once, before the prompt: %q", all)
	}
	if !strings.Contains(all, `title="✅ 已完成" steps=0 body="Deleted."`) {
		t.Fatalf("missing final card: %q", all)
	}
}

type questionCardPlatform struct {
	finalCardPlatform
	cards []QuestionCard
}

func (p *questionCardPlatform) SendQuestionCard(_ context.Context, _ any, card QuestionCard) error {
	p.cards = append(p.cards, card)
	return nil
}

func TestSendQuestionCard_OnlyInFinalMode(t *testing.T) {
	questions := []UserQuestion{
		{Header: "发货方式", Question: "怎么发货？", Options: []UserQuestionOption{{Label: "快递"}, {Label: "自提"}}},
		{Question: "发给谁？", MultiSelect: true},
	}
	for _, mode := range []string{"final", "rich"} {
		p := &questionCardPlatform{}
		p.n = "feishu"
		e := NewEngine("test", &stubAgent{}, []Platform{p}, "", LangChinese)
		e.SetDisplayConfig(DisplayCfg{CardMode: mode})
		e.sendAskQuestionPrompt(p, "ctx", questions, 0)
		e.sendAskQuestionPrompt(p, "ctx", questions, 1)
		if mode == "rich" {
			if len(p.cards) != 0 || len(p.getSent()) != 2 {
				t.Fatalf("rich mode must keep the regular prompt: cards=%d sent=%q", len(p.cards), p.getSent())
			}
			continue
		}
		if len(p.cards) != 2 || len(p.getSent()) != 0 {
			t.Fatalf("want two question cards only: cards=%#v sent=%q", p.cards, p.getSent())
		}
		if p.cards[0].Title != "🙋 发货方式 (1/2)" || p.cards[1].Title != "🙋 需要你确认 (2/2)" || p.cards[1].Index != 1 {
			t.Fatalf("unexpected titles: %q / %q", p.cards[0].Title, p.cards[1].Title)
		}
		if p.cards[0].InputLabel == p.cards[1].InputLabel {
			t.Fatal("multi-select input is an addition, not an alternative answer")
		}
	}
}
