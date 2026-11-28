package module

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
)

// Registry holds the installed modules and their command index.
type Registry struct {
	mu       sync.RWMutex
	order    []Module
	byID     map[string]Module
	commands map[string]Module
	defs     []settings.Def
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		byID:     make(map[string]Module),
		commands: make(map[string]Module),
	}
}

// Register validates and adds a module, including its enable setting.
func (r *Registry) Register(m Module) error {
	if m == nil {
		return fmt.Errorf("module: nil module")
	}
	id := strings.TrimSpace(m.ID())
	cmd := strings.ToLower(strings.TrimSpace(m.Command()))
	if id == "" {
		return fmt.Errorf("module: empty ID")
	}
	if cmd == "" {
		return fmt.Errorf("module %s: empty command", id)
	}
	if strings.ContainsAny(id, " .") {
		return fmt.Errorf("module %s: ID must not contain spaces or dots", id)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.byID[id]; exists {
		return fmt.Errorf("module %s: already registered", id)
	}
	if _, exists := r.commands[cmd]; exists {
		return fmt.Errorf("module %s: command %q already registered", id, cmd)
	}

	names := append([]string{cmd}, m.Aliases()...)
	for _, name := range names {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		if _, exists := r.commands[name]; exists {
			return fmt.Errorf("module %s: command %q already registered", id, name)
		}
	}

	r.byID[id] = m
	r.order = append(r.order, m)
	for _, name := range names {
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "" {
			r.commands[name] = m
		}
	}

	defs := append([]settings.Def{{
		Key:         EnabledKey(id),
		Title:       "Module " + m.Name(),
		Description: "Enable or disable the " + m.Name() + " module.",
		Type:        settings.TypeBool,
		Default:     "true",
		Level:       settings.LevelBot,
	}}, m.Settings()...)
	r.defs = append(r.defs, defs...)
	return nil
}

// MustRegister is Register for startup wiring.
func (r *Registry) MustRegister(m Module) {
	if err := r.Register(m); err != nil {
		panic(err)
	}
}

// Lookup finds a module by command or alias.
func (r *Registry) Lookup(cmd string) (Module, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.commands[strings.ToLower(strings.TrimSpace(cmd))]
	return m, ok
}

// ByID finds a module by ID.
func (r *Registry) ByID(id string) (Module, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.byID[id]
	return m, ok
}

// Modules returns installed modules in registration order.
func (r *Registry) Modules() []Module {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Module, len(r.order))
	copy(out, r.order)
	return out
}

// Settings returns every module setting, sorted by key.
func (r *Registry) Settings() []settings.Def {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]settings.Def, len(r.defs))
	copy(out, r.defs)
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// ModuleCatalog returns a human-readable list of modules for the AI catalog.
func (r *Registry) ModuleCatalog() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var b strings.Builder
	b.WriteString("Available bot commands:\n")
	for _, m := range r.order {
		b.WriteString(fmt.Sprintf("- /%s — %s", m.Command(), m.Description()))
		if len(m.Aliases()) > 0 {
			b.WriteString(fmt.Sprintf(" (aliases: %s)", strings.Join(m.Aliases(), ", ")))
		}
		b.WriteString("\n")
		if len(m.Usage()) > 0 {
			for _, u := range m.Usage() {
				b.WriteString(fmt.Sprintf("  Example: /%s\n", u))
			}
		}
	}
	return strings.TrimSpace(b.String())
}
