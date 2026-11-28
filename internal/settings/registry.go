// Package settings defines the typed configuration registry and resolves
// values with the precedence: chat override > global override > default.
package settings

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Level says where a definition can be overridden.
type Level string

const (
	// LevelBot definitions are global only.
	LevelBot Level = "bot"
	// LevelChat definitions can be overridden per chat.
	LevelChat Level = "chat"
)

// Type is the value type used for validation and form rendering.
type Type string

const (
	TypeBool   Type = "bool"
	TypeInt    Type = "int"
	TypeFloat  Type = "float"
	TypeString Type = "string"
	TypeText   Type = "text"
	TypeEnum   Type = "enum"
)

// Def describes one setting.
type Def struct {
	Key         string
	Title       string
	Description string
	Type        Type
	Default     string
	Level       Level
	GroupOnly   bool
	DMOnly      bool
	Options     []string
	Min         float64
	Max         float64
	Bounded     bool
	Restart     bool
}

// AppliesToGroup reports whether the definition is visible in a group.
func (d Def) AppliesToGroup() bool { return d.Level == LevelChat && !d.DMOnly }

// AppliesToDM reports whether the definition is visible in a DM.
func (d Def) AppliesToDM() bool { return d.Level == LevelChat && !d.GroupOnly }

// IsBool reports whether the value is a boolean (for templates).
func (d Def) IsBool() bool { return d.Type == TypeBool }

// IsEnum reports whether the value is an enum (for templates).
func (d Def) IsEnum() bool { return d.Type == TypeEnum }

// IsText reports whether the value is multi-line (for templates).
func (d Def) IsText() bool { return d.Type == TypeText }

// IsNumber reports whether the value is numeric (for templates).
func (d Def) IsNumber() bool { return d.Type == TypeInt || d.Type == TypeFloat }

// Step returns the HTML step attribute for numeric inputs.
func (d Def) Step() string {
	if d.Type == TypeInt {
		return "1"
	}
	if d.Type == TypeFloat {
		return "0.1"
	}
	return ""
}

// Validate normalizes and validates a raw value.
func (d Def) Validate(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	switch d.Type {
	case TypeBool:
		switch strings.ToLower(raw) {
		case "1", "true", "on", "yes", "sim":
			return "true", nil
		case "0", "false", "off", "no", "nao", "não":
			return "false", nil
		default:
			return "", fmt.Errorf("%s must be true or false", d.Key)
		}
	case TypeInt:
		n, err := strconv.Atoi(raw)
		if err != nil {
			return "", fmt.Errorf("%s must be an integer", d.Key)
		}
		if d.Bounded && (float64(n) < d.Min || float64(n) > d.Max) {
			return "", fmt.Errorf("%s must be between %g and %g", d.Key, d.Min, d.Max)
		}
		return strconv.Itoa(n), nil
	case TypeFloat:
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return "", fmt.Errorf("%s must be a number", d.Key)
		}
		if d.Bounded && (f < d.Min || f > d.Max) {
			return "", fmt.Errorf("%s must be between %g and %g", d.Key, d.Min, d.Max)
		}
		return strconv.FormatFloat(f, 'f', -1, 64), nil
	case TypeEnum:
		value := strings.ToLower(raw)
		for _, opt := range d.Options {
			if strings.EqualFold(opt, value) {
				return strings.ToLower(opt), nil
			}
		}
		return "", fmt.Errorf("%s must be one of: %s", d.Key, strings.Join(d.Options, ", "))
	case TypeText:
		if len(raw) > 20000 {
			return "", fmt.Errorf("%s is too long (max 20000 characters)", d.Key)
		}
		return raw, nil
	default:
		if len(raw) > 1000 {
			return "", fmt.Errorf("%s is too long (max 1000 characters)", d.Key)
		}
		return raw, nil
	}
}

// Registry holds every known definition.
type Registry struct {
	mu   sync.RWMutex
	defs map[string]Def
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{defs: make(map[string]Def)}
}

// Register adds definitions, rejecting duplicates and invalid metadata.
func (r *Registry) Register(defs ...Def) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range defs {
		if d.Key == "" {
			return fmt.Errorf("settings: definition with empty key")
		}
		if d.Type == "" {
			d.Type = TypeString
		}
		if d.Level == "" {
			d.Level = LevelBot
		}
		if d.Type == TypeEnum && len(d.Options) == 0 {
			return fmt.Errorf("settings: %s is an enum without options", d.Key)
		}
		if _, exists := r.defs[d.Key]; exists {
			return fmt.Errorf("settings: duplicate key %s", d.Key)
		}
		r.defs[d.Key] = d
	}
	return nil
}

// MustRegister is Register for init-time definitions.
func (r *Registry) MustRegister(defs ...Def) {
	if err := r.Register(defs...); err != nil {
		panic(err)
	}
}

// Get returns a definition.
func (r *Registry) Get(key string) (Def, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.defs[key]
	return d, ok
}

// All returns definitions sorted by key.
func (r *Registry) All() []Def {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Def, 0, len(r.defs))
	for _, d := range r.defs {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// Source identifies where an effective value came from.
type Source string

const (
	SourceDefault Source = "default"
	SourceGlobal  Source = "global"
	SourceChat    Source = "chat"
)

// Effective is a resolved value plus its origin.
type Effective struct {
	Def      Def
	Value    string
	Source   Source
	Editable bool
}
