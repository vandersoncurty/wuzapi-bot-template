package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
)

// MemoryScope identifies which memory bucket a fact belongs to.
type MemoryScope string

const (
	// ScopeChat is the shared memory of a group.
	ScopeChat MemoryScope = "chat"
	// ScopeParticipant is the memory of one user inside one group.
	ScopeParticipant MemoryScope = "participant"
	// ScopeDM is the private memory of a user.
	ScopeDM MemoryScope = "dm"
)

// Document renders the MEMORY.MD representation for a chat, including every
// participant when the chat is a group.
func (s *Service) Document(ctx context.Context, chatID string, isGroup bool) (string, error) {
	return s.DocumentFor(ctx, chatID, isGroup, "", true)
}

// DocumentFor renders the document for a specific viewer. When
// includeAllParticipants is false, only the viewer's participant memory is
// included.
func (s *Service) DocumentFor(ctx context.Context, chatID string, isGroup bool, viewerJID string, includeAllParticipants bool) (string, error) {
	personality, _, err := s.store.GetMemoryPersonality(ctx, docScope(isGroup), chatID)
	if err != nil {
		return "", err
	}

	if !isGroup {
		facts, err := s.store.ListFacts(ctx, string(ScopeDM), chatID, s.settings.GetInt(ctx, "ai.memory.dm.max_facts", chatID))
		if err != nil {
			return "", err
		}
		return renderDMDoc(personality, facts), nil
	}

	chatFacts, err := s.store.ListFacts(ctx, string(ScopeChat), chatID, s.settings.GetInt(ctx, "ai.memory.chat.max_facts", chatID))
	if err != nil {
		return "", err
	}

	participants := map[string][]store.Fact{}
	if includeAllParticipants {
		ids, err := s.store.ListParticipantIDs(ctx, chatID)
		if err != nil {
			return "", err
		}
		for _, id := range ids {
			facts, err := s.store.ListFacts(ctx, string(ScopeParticipant), participantScopeID(chatID, id),
				s.settings.GetInt(ctx, "ai.memory.participant.max_facts", chatID))
			if err != nil {
				return "", err
			}
			if len(facts) > 0 {
				participants[id] = facts
			}
		}
	} else if viewerJID != "" {
		facts, err := s.store.ListFacts(ctx, string(ScopeParticipant), participantScopeID(chatID, viewerJID),
			s.settings.GetInt(ctx, "ai.memory.participant.max_facts", chatID))
		if err != nil {
			return "", err
		}
		if len(facts) > 0 {
			participants[viewerJID] = facts
		}
	}

	return renderDoc(personality, chatFacts, participants, true), nil
}

func renderDoc(personality string, chatFacts []store.Fact, participants map[string][]store.Fact, isGroup bool) string {
	var b strings.Builder
	b.WriteString("# Personality\n")
	if strings.TrimSpace(personality) != "" {
		b.WriteString(strings.TrimSpace(personality))
		b.WriteString("\n")
	}
	b.WriteString("\n")

	if !isGroup {
		b.WriteString("# Facts\n")
		// DM facts are rendered by Document's caller; this branch is kept for
		// symmetry and returns only the personality when called directly.
		return strings.TrimRight(b.String(), "\n") + "\n"
	}

	b.WriteString("# Chat\n")
	for _, f := range chatFacts {
		b.WriteString("- ")
		b.WriteString(f.Fact)
		b.WriteString("\n")
	}
	if len(chatFacts) == 0 {
		b.WriteString("\n")
	}

	if len(participants) > 0 {
		b.WriteString("# Participants\n")
		keys := make([]string, 0, len(participants))
		for id := range participants {
			keys = append(keys, id)
		}
		sort.Strings(keys)
		for _, id := range keys {
			b.WriteString("## ")
			b.WriteString(id)
			b.WriteString("\n")
			for _, f := range participants[id] {
				b.WriteString("- ")
				b.WriteString(f.Fact)
				b.WriteString("\n")
			}
			b.WriteString("\n")
		}
	}

	return strings.TrimRight(b.String(), "\n") + "\n"
}

// renderDMDoc renders the full DM document.
func renderDMDoc(personality string, facts []store.Fact) string {
	var b strings.Builder
	b.WriteString("# Personality\n")
	if strings.TrimSpace(personality) != "" {
		b.WriteString(strings.TrimSpace(personality))
		b.WriteString("\n")
	}
	b.WriteString("\n# Facts\n")
	for _, f := range facts {
		b.WriteString("- ")
		b.WriteString(f.Fact)
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// SetPersonality stores the first block of MEMORY.MD.
func (s *Service) SetPersonality(ctx context.Context, chatID string, isGroup bool, text string) error {
	if err := s.store.SetMemoryPersonality(ctx, docScope(isGroup), chatID, strings.TrimSpace(text)); err != nil {
		return err
	}
	return s.mirrorDocument(ctx, chatID, isGroup)
}

// Personality returns the stored personality block.
func (s *Service) Personality(ctx context.Context, chatID string, isGroup bool) (string, error) {
	v, _, err := s.store.GetMemoryPersonality(ctx, docScope(isGroup), chatID)
	return v, err
}

// AddFact stores a fact and applies the configured cap.
func (s *Service) AddFact(ctx context.Context, chatID string, isGroup bool, scope MemoryScope, userJID, fact string) (bool, error) {
	fact = strings.TrimSpace(fact)
	if fact == "" {
		return false, fmt.Errorf("ai: empty fact")
	}
	if len(fact) > 500 {
		fact = fact[:500]
	}
	scopeName, scopeID, err := s.resolveScope(chatID, isGroup, scope, userJID)
	if err != nil {
		return false, err
	}
	inserted, err := s.store.AddFact(ctx, scopeName, scopeID, fact)
	if err != nil {
		return false, err
	}
	if inserted {
		if err := s.store.TrimFacts(ctx, scopeName, scopeID, s.factCap(ctx, chatID, isGroup, scope)); err != nil {
			return true, err
		}
		if err := s.mirrorDocument(ctx, chatID, isGroup); err != nil {
			s.log.Warn("failed to mirror memory", "chat", chatID, "error", err)
		}
	}
	return inserted, nil
}

// ClearFacts removes every fact of a scope.
func (s *Service) ClearFacts(ctx context.Context, chatID string, isGroup bool, scope MemoryScope, userJID string) (int64, error) {
	scopeName, scopeID, err := s.resolveScope(chatID, isGroup, scope, userJID)
	if err != nil {
		return 0, err
	}
	n, err := s.store.ClearFacts(ctx, scopeName, scopeID)
	if err != nil {
		return 0, err
	}
	if err := s.mirrorDocument(ctx, chatID, isGroup); err != nil {
		s.log.Warn("failed to mirror memory", "chat", chatID, "error", err)
	}
	return n, nil
}

// DeleteFact removes a fact by id and refreshes the mirror.
func (s *Service) DeleteFact(ctx context.Context, id int64) error {
	fact, err := s.store.GetFact(ctx, id)
	if err != nil {
		return err
	}
	if fact == nil {
		return nil
	}
	if err := s.store.DeleteFact(ctx, id); err != nil {
		return err
	}
	chatID, isGroup := chatFromScope(*fact)
	if chatID != "" {
		if err := s.mirrorDocument(ctx, chatID, isGroup); err != nil {
			s.log.Warn("failed to mirror memory", "chat", chatID, "error", err)
		}
	}
	return nil
}

func (s *Service) resolveScope(chatID string, isGroup bool, scope MemoryScope, userJID string) (string, string, error) {
	switch scope {
	case ScopeChat:
		if !isGroup {
			return "", "", fmt.Errorf("ai: chat memory is only available in groups")
		}
		return string(ScopeChat), chatID, nil
	case ScopeParticipant:
		if !isGroup {
			return "", "", fmt.Errorf("ai: participant memory is only available in groups")
		}
		if strings.TrimSpace(userJID) == "" {
			return "", "", fmt.Errorf("ai: participant memory requires a user")
		}
		return string(ScopeParticipant), participantScopeID(chatID, userJID), nil
	case ScopeDM:
		if strings.TrimSpace(chatID) == "" {
			return "", "", fmt.Errorf("ai: dm memory requires a user")
		}
		return string(ScopeDM), chatID, nil
	default:
		return "", "", fmt.Errorf("ai: unknown memory scope %q", scope)
	}
}

func (s *Service) factCap(ctx context.Context, chatID string, isGroup bool, scope MemoryScope) int {
	switch scope {
	case ScopeChat:
		return s.settings.GetInt(ctx, "ai.memory.chat.max_facts", chatID)
	case ScopeParticipant:
		return s.settings.GetInt(ctx, "ai.memory.participant.max_facts", chatID)
	case ScopeDM:
		return s.settings.GetInt(ctx, "ai.memory.dm.max_facts", chatID)
	default:
		return 100
	}
}

func (s *Service) mirrorDocument(ctx context.Context, chatID string, isGroup bool) error {
	if !s.mirror {
		return nil
	}
	doc, err := s.documentAll(ctx, chatID, isGroup)
	if err != nil {
		return err
	}
	scope := docScope(isGroup)
	sum := sha256.Sum256([]byte(scope + "/" + chatID))
	name := hex.EncodeToString(sum[:8]) + ".md"

	s.mirrorMu.Lock()
	defer s.mirrorMu.Unlock()
	if err := os.MkdirAll(s.mirrorDir, 0o750); err != nil {
		return fmt.Errorf("ai: create mirror dir: %w", err)
	}
	path := filepath.Join(s.mirrorDir, name)
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		return fmt.Errorf("ai: write mirror: %w", err)
	}
	return nil
}

// documentAll renders the complete document, including every participant.
func (s *Service) documentAll(ctx context.Context, chatID string, isGroup bool) (string, error) {
	personality, _, err := s.store.GetMemoryPersonality(ctx, docScope(isGroup), chatID)
	if err != nil {
		return "", err
	}
	if !isGroup {
		facts, err := s.store.ListFacts(ctx, string(ScopeDM), chatID, s.settings.GetInt(ctx, "ai.memory.dm.max_facts", chatID))
		if err != nil {
			return "", err
		}
		return renderDMDoc(personality, facts), nil
	}

	chatFacts, err := s.store.ListFacts(ctx, string(ScopeChat), chatID, s.settings.GetInt(ctx, "ai.memory.chat.max_facts", chatID))
	if err != nil {
		return "", err
	}
	participants := map[string][]store.Fact{}
	ids, err := s.store.ListParticipantIDs(ctx, chatID)
	if err != nil {
		return "", err
	}
	for _, id := range ids {
		facts, err := s.store.ListFacts(ctx, string(ScopeParticipant), participantScopeID(chatID, id),
			s.settings.GetInt(ctx, "ai.memory.participant.max_facts", chatID))
		if err != nil {
			return "", err
		}
		if len(facts) > 0 {
			participants[id] = facts
		}
	}
	return renderDoc(personality, chatFacts, participants, true), nil
}

func docScope(isGroup bool) string {
	if isGroup {
		return "chat"
	}
	return "dm"
}

func participantScopeID(chatID, userJID string) string { return chatID + "|" + userJID }

func chatFromScope(f store.Fact) (string, bool) {
	switch f.Scope {
	case "chat":
		return f.ScopeID, true
	case "dm":
		return f.ScopeID, false
	case "participant":
		if i := strings.IndexByte(f.ScopeID, '|'); i > 0 {
			return f.ScopeID[:i], true
		}
	}
	return "", false
}
