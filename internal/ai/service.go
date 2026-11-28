package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/config"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
)

// ErrNotConfigured is returned when no API key is available.
var ErrNotConfigured = errors.New("ai: API key is not configured")

// ErrDisabled is returned when AI is disabled for the chat.
var ErrDisabled = errors.New("ai: disabled for this chat")

// ErrRateLimited is returned when the AI rate limit is exceeded.
var ErrRateLimited = errors.New("ai: rate limit exceeded")

// Service orchestrates prompts, history and memory.
type Service struct {
	cfg       config.AIConfig
	store     *store.Store
	settings  *settings.Service
	client    *Client
	log       *slog.Logger
	soul      string
	soulPath  string
	mirror    bool
	mirrorDir string
	mirrorMu  sync.Mutex
	extractCh chan struct{}
	rlMu      sync.Mutex
	rlTokens  float64
	rlLast    time.Time
	rlRate    int // tokens per minute
}

// New builds the AI service and loads SOUL.MD.
func New(cfg config.AIConfig, st *store.Store, set *settings.Service, log *slog.Logger, mirror bool, mirrorDir string) (*Service, error) {
	soul, source, err := LoadSoul(cfg.SoulPath)
	if err != nil {
		return nil, err
	}
	s := &Service{
		cfg:       cfg,
		store:     st,
		settings:  set,
		client:    NewClient(cfg.BaseURL, cfg.APIKey, cfg.Timeout),
		log:       log,
		soul:      soul,
		soulPath:  source,
		mirror:    mirror,
		mirrorDir: mirrorDir,
		extractCh: make(chan struct{}, 2),
		rlRate:    cfg.RateLimit,
		rlTokens:  float64(cfg.RateLimit),
		rlLast:    time.Now(),
	}
	log.Info("ai configured", "model", cfg.Model, "base_url", cfg.BaseURL, "soul", source, "api_key", cfg.APIKey != "", "rate_limit", cfg.RateLimit)
	return s, nil
}

// Configured reports whether an API key is present.
func (s *Service) Configured() bool { return strings.TrimSpace(s.cfg.APIKey) != "" }

// SoulSource reports where SOUL.MD came from.
func (s *Service) SoulSource() string { return s.soulPath }

// Enabled reports whether AI is enabled for a chat.
func (s *Service) Enabled(ctx context.Context, chatID string) bool {
	return s.settings.GetBool(ctx, "ai.enabled", chatID)
}

// allowRequest implements a simple token bucket rate limiter.
// Returns true if a request is allowed, false if rate limit is exceeded.
func (s *Service) allowRequest() bool {
	if s.rlRate <= 0 {
		return true // rate limit disabled
	}
	s.rlMu.Lock()
	defer s.rlMu.Unlock()

	now := time.Now()
	elapsed := now.Sub(s.rlLast).Minutes()
	if elapsed > 0 {
		s.rlTokens += elapsed * float64(s.rlRate)
		if s.rlTokens > float64(s.rlRate) {
			s.rlTokens = float64(s.rlRate)
		}
		s.rlLast = now
	}

	if s.rlTokens < 1 {
		return false
	}
	s.rlTokens--
	return true
}

// ChatRequest is one user turn.
type ChatRequest struct {
	ChatID        string
	IsGroup       bool
	SenderJID     string
	SenderName    string
	MessageID     string
	Prompt        string
	ModuleCatalog string
}

// ChatResult is the assistant answer plus metadata.
type ChatResult struct {
	Content string
	Model   string
	Usage   Usage
}

// Chat builds the prompt, calls the provider and stores the exchange.
func (s *Service) Chat(ctx context.Context, req ChatRequest) (*ChatResult, error) {
	if !s.Configured() {
		return nil, ErrNotConfigured
	}
	if !s.Enabled(ctx, req.ChatID) {
		return nil, ErrDisabled
	}
	if !s.allowRequest() {
		return nil, ErrRateLimited
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("ai: empty prompt")
	}
	if len(prompt) > 12000 {
		prompt = prompt[:12000]
	}

	system := s.systemPrompt(ctx, req)
	messages := []ChatMessage{{Role: "system", Content: system}}
	messages = append(messages, s.history(ctx, req)...)
	messages = append(messages, ChatMessage{Role: "user", Content: prompt})

	model := s.settings.Get(ctx, "ai.model", "")
	if model == "" {
		model = s.cfg.Model
	}
	resp, err := s.client.Complete(ctx, CompletionRequest{
		Model:       model,
		Messages:    messages,
		MaxTokens:   s.settings.GetInt(ctx, "ai.max_tokens", ""),
		Temperature: s.settings.GetFloat(ctx, "ai.temperature", ""),
	})
	if err != nil {
		return nil, err
	}

	// Strip thinking/reasoning tags that some models leak into responses.
	content := stripThinking(resp.Content)

	// Persist after a successful call. Storage failures must not hide the answer.
	if err := s.store.AppendAIMessage(ctx, store.AIMessage{
		ChatJID: req.ChatID, SenderJID: req.SenderJID, SenderName: req.SenderName,
		WAMessageID: req.MessageID, Role: "user", Content: prompt,
	}); err != nil {
		s.log.Error("failed to store user turn", "chat", req.ChatID, "error", err)
	}
	if err := s.store.AppendAIMessage(ctx, store.AIMessage{
		ChatJID: req.ChatID, SenderJID: req.SenderJID, SenderName: req.SenderName,
		WAMessageID: req.MessageID, Role: "assistant", Content: content,
	}); err != nil {
		s.log.Error("failed to store assistant turn", "chat", req.ChatID, "error", err)
	}

	s.maybeExtract(req, content)

	return &ChatResult{Content: content, Model: resp.Model, Usage: resp.Usage}, nil
}

func (s *Service) systemPrompt(ctx context.Context, req ChatRequest) string {
	var b strings.Builder
	b.WriteString(s.soul)
	b.WriteString("\n\n")

	personality, _, err := s.store.GetMemoryPersonality(ctx, docScope(req.IsGroup), req.ChatID)
	if err != nil {
		s.log.Warn("failed to load personality", "chat", req.ChatID, "error", err)
	}
	if strings.TrimSpace(personality) != "" {
		b.WriteString("# Personality\n")
		b.WriteString(strings.TrimSpace(personality))
		b.WriteString("\n\n")
	}

	if memory := s.memoryBlock(ctx, req); memory != "" {
		b.WriteString("# Memory\n")
		b.WriteString(memory)
		b.WriteString("\n")
	}

	if strings.TrimSpace(req.ModuleCatalog) != "" {
		b.WriteString("\n# Bot Functions\n")
		b.WriteString(req.ModuleCatalog)
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

func (s *Service) memoryBlock(ctx context.Context, req ChatRequest) string {
	if !s.settings.GetBool(ctx, "ai.memory.enabled", req.ChatID) {
		return ""
	}
	var b strings.Builder

	if !req.IsGroup {
		s.writeFacts(&b, "Memory about the user", s.listFacts(ctx, ScopeDM, req.ChatID, req.ChatID))
		return strings.TrimSpace(b.String())
	}

	s.writeFacts(&b, "Group memory", s.listFacts(ctx, ScopeChat, req.ChatID, req.ChatID))

	if s.settings.GetBool(ctx, "ai.memory.participant.enabled", req.ChatID) && req.SenderJID != "" {
		facts, err := s.store.ListFacts(ctx, string(ScopeParticipant), participantScopeID(req.ChatID, req.SenderJID),
			s.settings.GetInt(ctx, "ai.memory.participant.max_facts", req.ChatID))
		if err != nil {
			s.log.Warn("failed to load participant memory", "error", err)
		}
		s.writeFacts(&b, "Memory about "+displayName(req.SenderName, req.SenderJID)+" in this group", facts)
	}

	if s.settings.GetBool(ctx, "ai.memory.use_dm", req.ChatID) &&
		s.settings.GetBool(ctx, "ai.memory.share_dm", req.SenderJID) && req.SenderJID != "" {
		facts, err := s.store.ListFacts(ctx, string(ScopeDM), req.SenderJID,
			s.settings.GetInt(ctx, "ai.memory.dm.max_facts", req.SenderJID))
		if err != nil {
			s.log.Warn("failed to load dm memory", "error", err)
		}
		s.writeFacts(&b, "Memory about "+displayName(req.SenderName, req.SenderJID)+" from private chat", facts)
	}

	return strings.TrimSpace(b.String())
}

func (s *Service) listFacts(ctx context.Context, scope MemoryScope, scopeID, chatID string) []store.Fact {
	var max int
	switch scope {
	case ScopeChat:
		max = s.settings.GetInt(ctx, "ai.memory.chat.max_facts", chatID)
	case ScopeParticipant:
		max = s.settings.GetInt(ctx, "ai.memory.participant.max_facts", chatID)
	default:
		max = s.settings.GetInt(ctx, "ai.memory.dm.max_facts", chatID)
	}
	facts, err := s.store.ListFacts(ctx, string(scope), scopeID, max)
	if err != nil {
		s.log.Warn("failed to load memory facts", "scope", scope, "scope_id", scopeID, "error", err)
		return nil
	}
	return facts
}

func (s *Service) writeFacts(b *strings.Builder, title string, facts []store.Fact) {
	if len(facts) == 0 {
		return
	}
	b.WriteString(title)
	b.WriteString(":\n")
	for _, f := range facts {
		b.WriteString("- ")
		b.WriteString(f.Fact)
		b.WriteString("\n")
	}
	b.WriteString("\n")
}

func (s *Service) history(ctx context.Context, req ChatRequest) []ChatMessage {
	limit := s.settings.GetInt(ctx, "ai.history.limit", req.ChatID)
	if limit <= 0 {
		return nil
	}
	stored, err := s.store.ListAIMessages(ctx, req.ChatID, limit)
	if err != nil {
		s.log.Warn("failed to load history", "chat", req.ChatID, "error", err)
		return nil
	}
	out := make([]ChatMessage, 0, len(stored))
	for _, m := range stored {
		content := m.Content
		if req.IsGroup && m.Role == "user" {
			content = displayName(m.SenderName, m.SenderJID) + ": " + content
		}
		out = append(out, ChatMessage{Role: m.Role, Content: content})
	}
	return out
}

// ResetHistory clears the stored turns of a chat.
func (s *Service) ResetHistory(ctx context.Context, chatID string) (int64, error) {
	return s.store.ClearAIMessages(ctx, chatID)
}

func (s *Service) maybeExtract(req ChatRequest, answer string) {
	ctx := context.Background()
	if !s.settings.GetBool(ctx, "ai.memory.enabled", req.ChatID) ||
		!s.settings.GetBool(ctx, "ai.memory.auto", req.ChatID) {
		return
	}
	every := s.settings.GetInt(ctx, "ai.memory.extract_every", req.ChatID)
	if every <= 0 {
		return
	}
	count, err := s.store.CountAIMessages(ctx, req.ChatID)
	if err != nil || count == 0 {
		return
	}
	if count%int64(2*every) != 0 {
		return
	}

	select {
	case s.extractCh <- struct{}{}:
	default:
		return // already extracting; skip this window
	}

	go func() {
		defer func() { <-s.extractCh }()
		extractCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := s.extract(extractCtx, req, answer); err != nil {
			s.log.Warn("memory extraction failed", "chat", req.ChatID, "error", err)
		}
	}()
}

// ClearPersonality removes the personality block for a chat.
func (s *Service) ClearPersonality(ctx context.Context, chatJID string, isGroup bool) error {
	scope := docScope(isGroup)
	if err := s.store.SetMemoryPersonality(ctx, scope, chatJID, ""); err != nil {
		return fmt.Errorf("ai: clear personality: %w", err)
	}
	return nil
}

func displayName(name, jid string) string {
	if strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	if i := strings.IndexByte(jid, '@'); i > 0 {
		return jid[:i]
	}
	return "user"
}

// stripThinking removes chain-of-thought / reasoning blocks that some models
// (e.g. DeepSeek R1, Qwen with thinking mode) leak into the final response.
// It handles the most common tag formats used by OpenAI-compatible providers.
func stripThinking(text string) string {
	patterns := []struct {
		open, close string
	}{
		{"<thinking>", "</thinking>"},
		{"<thought>", "</thought>"},
		{"<reasoning>", "</reasoning>"},
		{"<thought_process>", "</thought_process>"},
		{"<internal_thought>", "</internal_thought>"},
		{"<|thinking|>", "<|/thinking|>"},
	}

	result := text
	for _, p := range patterns {
		for {
			start := strings.Index(result, p.open)
			if start < 0 {
				break
			}
			end := strings.Index(result[start+len(p.open):], p.close)
			if end < 0 {
				// Unclosed tag: remove from start to end of string
				result = result[:start]
				break
			}
			result = result[:start] + result[start+len(p.open)+end+len(p.close):]
		}
	}

	// Also strip common "Thinking:" / "思考:" prefixes at the start of lines.
	lines := strings.Split(result, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Thinking:") ||
			strings.HasPrefix(trimmed, "thinking:") ||
			strings.HasPrefix(trimmed, "思考:") ||
			strings.HasPrefix(trimmed, "思考过程:") ||
			strings.HasPrefix(trimmed, "Reasoning:") ||
			strings.HasPrefix(trimmed, "reasoning:") {
			lines[i] = ""
		}
	}
	result = strings.Join(lines, "\n")

	// Collapse multiple blank lines into one.
	for strings.Contains(result, "\n\n\n") {
		result = strings.ReplaceAll(result, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(result)
}
