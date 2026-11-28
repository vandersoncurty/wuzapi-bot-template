package settings

import (
	"context"
	"fmt"
	"strconv"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
)

// Service resolves and mutates settings.
type Service struct {
	store *store.Store
	reg   *Registry
}

// NewService wires the registry to the database.
func NewService(st *store.Store, reg *Registry) *Service {
	return &Service{store: st, reg: reg}
}

// Registry exposes the definitions.
func (s *Service) Registry() *Registry { return s.reg }

// Lookup resolves one key for a chat. Pass chatID == "" for the bot context.
func (s *Service) Lookup(ctx context.Context, key, chatID string) (string, Source, error) {
	def, ok := s.reg.Get(key)
	if !ok {
		return "", "", fmt.Errorf("unknown setting %q", key)
	}
	if def.Level == LevelChat && chatID != "" {
		v, found, err := s.store.GetSetting(ctx, string(LevelChat), chatID, key)
		if err != nil {
			return "", "", err
		}
		if found {
			return v, SourceChat, nil
		}
	}
	v, found, err := s.store.GetSetting(ctx, string(LevelBot), "", key)
	if err != nil {
		return "", "", err
	}
	if found {
		return v, SourceGlobal, nil
	}
	return def.Default, SourceDefault, nil
}

// Get returns the effective value, falling back to the default on error.
func (s *Service) Get(ctx context.Context, key, chatID string) string {
	v, _, err := s.Lookup(ctx, key, chatID)
	if err != nil {
		if def, ok := s.reg.Get(key); ok {
			return def.Default
		}
		return ""
	}
	return v
}

// GetBool resolves a boolean.
func (s *Service) GetBool(ctx context.Context, key, chatID string) bool {
	def, ok := s.reg.Get(key)
	if !ok {
		return false
	}
	v := s.Get(ctx, key, chatID)
	normalized, err := def.Validate(v)
	if err != nil {
		return def.Default == "true"
	}
	return normalized == "true"
}

// GetInt resolves an integer.
func (s *Service) GetInt(ctx context.Context, key, chatID string) int {
	def, ok := s.reg.Get(key)
	if !ok {
		return 0
	}
	v := s.Get(ctx, key, chatID)
	n, err := strconv.Atoi(v)
	if err != nil {
		n, _ = strconv.Atoi(def.Default)
	}
	return n
}

// GetFloat resolves a float.
func (s *Service) GetFloat(ctx context.Context, key, chatID string) float64 {
	def, ok := s.reg.Get(key)
	if !ok {
		return 0
	}
	f, err := strconv.ParseFloat(s.Get(ctx, key, chatID), 64)
	if err != nil {
		f, _ = strconv.ParseFloat(def.Default, 64)
	}
	return f
}

// Set validates and stores an override. For a bot-level definition chatID must
// be empty; for a chat-level definition an empty chatID stores the global
// override.
func (s *Service) Set(ctx context.Context, key, chatID, raw string) error {
	def, ok := s.reg.Get(key)
	if !ok {
		return fmt.Errorf("unknown setting %q", key)
	}
	value, err := def.Validate(raw)
	if err != nil {
		return err
	}
	scope, scopeID := string(LevelBot), ""
	if def.Level == LevelChat && chatID != "" {
		scope, scopeID = string(LevelChat), chatID
	}
	return s.store.SetSetting(ctx, scope, scopeID, key, value)
}

// Unset removes an override, restoring the inherited value.
func (s *Service) Unset(ctx context.Context, key, chatID string) error {
	def, ok := s.reg.Get(key)
	if !ok {
		return fmt.Errorf("unknown setting %q", key)
	}
	if def.Level == LevelChat && chatID != "" {
		return s.store.DeleteSetting(ctx, string(LevelChat), chatID, key)
	}
	return s.store.DeleteSetting(ctx, string(LevelBot), "", key)
}

// EffectiveBot returns every bot-level definition.
func (s *Service) EffectiveBot(ctx context.Context) ([]Effective, error) {
	var out []Effective
	for _, def := range s.reg.All() {
		if def.Level != LevelBot {
			continue
		}
		v, source, err := s.Lookup(ctx, def.Key, "")
		if err != nil {
			return nil, err
		}
		out = append(out, Effective{Def: def, Value: v, Source: source, Editable: true})
	}
	return out, nil
}

// EffectiveChat returns chat-level definitions plus inherited bot-level ones.
func (s *Service) EffectiveChat(ctx context.Context, chatID string, isGroup bool) ([]Effective, error) {
	var out []Effective
	for _, def := range s.reg.All() {
		switch def.Level {
		case LevelBot:
			v, source, err := s.Lookup(ctx, def.Key, "")
			if err != nil {
				return nil, err
			}
			out = append(out, Effective{Def: def, Value: v, Source: source, Editable: false})
		case LevelChat:
			if isGroup && def.DMOnly {
				continue
			}
			if !isGroup && def.GroupOnly {
				continue
			}
			v, source, err := s.Lookup(ctx, def.Key, chatID)
			if err != nil {
				return nil, err
			}
			out = append(out, Effective{Def: def, Value: v, Source: source, Editable: true})
		}
	}
	return out, nil
}

// Overrides lists explicitly stored values for a scope (used by the panel).
func (s *Service) Overrides(ctx context.Context, chatID string) (map[string]string, error) {
	scope, scopeID := string(LevelBot), ""
	if chatID != "" {
		scope, scopeID = string(LevelChat), chatID
	}
	rows, err := s.store.ListSettings(ctx, scope, scopeID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	return out, nil
}
