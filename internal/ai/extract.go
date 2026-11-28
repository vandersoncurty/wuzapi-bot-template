package ai

import (
	"context"
	"fmt"
	"strings"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
)

const extractSystemPrompt = `You maintain long-term memory for a WhatsApp bot.

Extract only durable facts explicitly stated in the exchange. Do not guess, do not
infer sensitive data and never store passwords, tokens or financial data.

Return at most 6 lines. Each line must start with one of:
CHAT: a durable fact about the group
USER: a durable fact about the current user

If nothing is worth remembering, return exactly NONE.`

// extract asks the model for durable facts and stores them.
func (s *Service) extract(ctx context.Context, req ChatRequest, answer string) error {
	model := s.settings.Get(ctx, "ai.model", "")
	if model == "" {
		model = s.cfg.Model
	}

	userTurn := fmt.Sprintf("Current user: %s (%s)\nChat type: %s\n\nUser message:\n%s\n\nAssistant answer:\n%s",
		displayName(req.SenderName, req.SenderJID), req.SenderJID, chatKind(req.IsGroup), req.Prompt, answer)

	resp, err := s.client.Complete(ctx, CompletionRequest{
		Model: model,
		Messages: []ChatMessage{
			{Role: "system", Content: extractSystemPrompt},
			{Role: "user", Content: userTurn},
		},
		MaxTokens:   300,
		Temperature: 0.1,
	})
	if err != nil {
		return err
	}

	participantEnabled := s.settings.GetBool(ctx, "ai.memory.participant.enabled", req.ChatID)
	inserted := 0
	for _, line := range strings.Split(resp.Content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.EqualFold(line, "NONE") {
			continue
		}
		kind, fact := splitFactLine(line)
		if fact == "" {
			continue
		}

		switch {
		case req.IsGroup && kind == "CHAT":
			if ok, err := s.AddFact(ctx, req.ChatID, true, ScopeChat, "", fact); err != nil {
				return err
			} else if ok {
				inserted++
			}
		case req.IsGroup && kind == "USER":
			if !participantEnabled || req.SenderJID == "" {
				continue
			}
			if ok, err := s.AddFact(ctx, req.ChatID, true, ScopeParticipant, req.SenderJID, fact); err != nil {
				return err
			} else if ok {
				inserted++
			}
		case !req.IsGroup && (kind == "USER" || kind == "CHAT"):
			if ok, err := s.AddFact(ctx, req.ChatID, false, ScopeDM, req.SenderJID, fact); err != nil {
				return err
			} else if ok {
				inserted++
			}
		}
	}

	if inserted > 0 {
		s.log.Info("memory facts extracted", "chat", req.ChatID, "inserted", inserted)
	}
	return nil
}

func splitFactLine(line string) (kind, fact string) {
	line = strings.TrimSpace(strings.TrimLeft(line, "-*• "))
	upper := strings.ToUpper(line)
	switch {
	case strings.HasPrefix(upper, "CHAT:"):
		return "CHAT", cleanFact(line[len("CHAT:"):])
	case strings.HasPrefix(upper, "USER:"):
		return "USER", cleanFact(line[len("USER:"):])
	default:
		return "", ""
	}
}

func cleanFact(v string) string {
	v = strings.TrimSpace(v)
	v = strings.Trim(v, "\"'`")
	if len(v) > 500 {
		v = v[:500]
	}
	return v
}

func chatKind(isGroup bool) string {
	if isGroup {
		return "group"
	}
	return "direct message"
}

// CountFacts is a helper for status commands.
func (s *Service) CountFacts(ctx context.Context, scope MemoryScope, scopeID string) (int64, error) {
	return s.store.CountFacts(ctx, string(scope), scopeID)
}

// RecentFacts returns facts for the panel.
func (s *Service) RecentFacts(ctx context.Context, scope MemoryScope, scopeID string, limit int) ([]store.Fact, error) {
	return s.store.ListFacts(ctx, string(scope), scopeID, limit)
}
