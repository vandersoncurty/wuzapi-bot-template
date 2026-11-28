package ai

import (
	_ "embed"
	"fmt"
	"os"
	"strings"
)

//go:embed default_soul.md
var defaultSoul string

// LoadSoul reads a custom SOUL.MD or falls back to the embedded default.
func LoadSoul(path string) (string, string, error) {
	if strings.TrimSpace(path) != "" {
		raw, err := os.ReadFile(path)
		if err == nil {
			if text := strings.TrimSpace(string(raw)); text != "" {
				return text, path, nil
			}
		} else if !os.IsNotExist(err) {
			return "", "", fmt.Errorf("ai: read soul file: %w", err)
		}
	}
	return strings.TrimSpace(defaultSoul), "embedded", nil
}
