package bot

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/wa"
)

type job struct {
	event    *wa.Event
	received time.Time
}

// WebhookHandler returns the HTTP handler that receives WuzAPI events.
func (b *Bot) WebhookHandler() http.Handler {
	return http.HandlerFunc(b.handleWebhook)
}

func (b *Bot) handleWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	max := b.cfg.WebhookMaxBody
	if max <= 0 {
		max = 2 << 20
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, max))
	if err != nil {
		b.log.Warn("webhook body rejected", "error", err)
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "body too large"})
		return
	}

	if b.cfg.WuzAPI.HMACKey != "" {
		signature := r.Header.Get("x-hmac-signature")
		if !validHMAC(b.cfg.WuzAPI.HMACKey, body, signature) {
			b.log.Warn("webhook rejected: invalid HMAC", "remote", r.RemoteAddr)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "invalid signature"})
			return
		}
	}

	env, ev, err := wa.ParseBody(body, r.Header.Get("Content-Type"))
	if err != nil {
		if errors.Is(err, wa.ErrNotMessage) {
			b.log.Info("webhook received non-message event", "type", env.Type)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": true})
			return
		}
		b.log.Warn("webhook parse failed", "error", err)
		// A malformed payload will not improve on retry.
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": true})
		return
	}
	if env.Type != "Message" {
		b.log.Debug("webhook ignored: not a Message event", "type", env.Type)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": true})
		return
	}
	if ev.Info.IsFromMe {
		b.log.Debug("webhook ignored: sent by me", "chat", ev.Info.Chat, "message_id", ev.Info.ID)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": true})
		return
	}
	b.log.Info("webhook message received", "chat", ev.Info.Chat, "sender", ev.Info.Sender, "message_id", ev.Info.ID, "text", ev.Message.Text(), "mentions", ev.Message.Mentions())
	if !ev.Message.IsActionable() {
		b.log.Debug("webhook ignored: not actionable", "chat", ev.Info.Chat, "message_id", ev.Info.ID)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": true})
		return
	}

	key := ev.Info.Chat + ":" + ev.Info.ID
	fresh, err := b.store.MarkProcessed(r.Context(), key)
	if err != nil {
		b.log.Error("failed to record webhook event", "key", key, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false})
		return
	}
	if !fresh {
		b.log.Debug("webhook ignored: duplicate event", "key", key)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "duplicate": true})
		return
	}

	j := job{event: ev, received: time.Now()}
	if b.enqueue(j) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	// The queue is saturated or shutting down. Process inline so the event is
	// never lost; WuzAPI's retry would be treated as a duplicate.
	b.log.Warn("job queue unavailable; processing inline", "chat", ev.Info.Chat)
	b.handle(j)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func validHMAC(secret string, body []byte, header string) bool {
	header = strings.TrimSpace(strings.ToLower(header))
	if header == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(header))
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
