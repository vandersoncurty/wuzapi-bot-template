package bot

import (
	"net/http"
	"time"
)

// HealthHandler returns liveness information.
func (b *Bot) HealthHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"status":         "ok",
			"version":        b.version,
			"uptime_seconds": int(time.Since(b.startedAt).Seconds()),
			"queue":          len(b.jobs),
		})
	})
}
