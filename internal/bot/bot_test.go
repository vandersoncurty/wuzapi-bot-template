package bot

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/config"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/modules/ping"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/perms"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/wuzapi"
)

type stubGroups struct{}

func (stubGroups) GroupInfo(context.Context, string) (*wuzapi.GroupInfo, error) {
	return nil, errors.New("group info unavailable in test")
}

func newTestBot(t *testing.T, hmacKey string) (*Bot, <-chan wuzapi.SendTextRequest) {
	t.Helper()
	ctx := context.Background()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sent := make(chan wuzapi.SendTextRequest, 16)
	wuz := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/send/text" {
			http.NotFound(w, r)
			return
		}
		var req wuzapi.SendTextRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		sent <- req
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"code":200,"success":true,"data":{"Id":"out","Details":"Sent"}}`)
	}))
	t.Cleanup(wuz.Close)

	reg := settings.NewRegistry()
	reg.MustRegister(
		settings.Def{Key: "bot.command_prefix", Type: settings.TypeString, Default: "/", Level: settings.LevelBot},
		settings.Def{Key: "bot.rate_limit_per_minute", Type: settings.TypeInt, Default: "20", Level: settings.LevelBot},
		settings.Def{Key: "bot.denied_notice", Type: settings.TypeBool, Default: "true", Level: settings.LevelBot},
		settings.Def{Key: "access.group.default", Type: settings.TypeEnum, Default: "allow_admin", Level: settings.LevelBot, Options: []string{"allow_admin", "allow_all", "deny_all"}},
		settings.Def{Key: "access.dm.default", Type: settings.TypeEnum, Default: "deny_all", Level: settings.LevelBot, Options: []string{"deny_all", "allow_all"}},
	)
	modules := module.NewRegistry()
	modules.MustRegister(ping.New())
	if err := reg.Register(modules.Settings()...); err != nil {
		t.Fatal(err)
	}

	set := settings.NewService(st, reg)
	client := wuzapi.New(wuz.URL, "token", 2*time.Second)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	permissions := perms.NewService(st, set, stubGroups{}, []string{"5511999999999@s.whatsapp.net"}, log)

	b := New(Options{
		Config: &config.Config{
			AdminIDs:       []string{"5511999999999@s.whatsapp.net"},
			WebhookMaxBody: 2 << 20,
			WuzAPI:         config.WuzAPIConfig{HMACKey: hmacKey},
		},
		Logger:    log,
		Store:     st,
		Settings:  set,
		Perms:     permissions,
		Client:    client,
		Registry:  modules,
		Version:   "test",
		StartedAt: time.Now(),
	})
	b.Start(context.Background())
	t.Cleanup(b.Stop)
	return b, sent
}

func webhookBody(id string) string {
	return fmt.Sprintf(`{
		"type":"Message",
		"event":{
			"Info":{
				"Chat":"5511999999999@s.whatsapp.net",
				"Sender":"5511999999999@s.whatsapp.net",
				"IsGroup":false,
				"ID":%q,
				"PushName":"Admin",
				"Timestamp":"2026-01-02T15:04:05Z"
			},
			"Message":{"conversation":"/ping"}
		}
	}`, id)
}

func doWebhook(b *Bot, body, signature string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if signature != "" {
		req.Header.Set("x-hmac-signature", signature)
	}
	rec := httptest.NewRecorder()
	b.WebhookHandler().ServeHTTP(rec, req)
	return rec
}

func sign(body, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestWebhookRunsCommand(t *testing.T) {
	b, sent := newTestBot(t, "")
	body := webhookBody("MSG1")

	rec := doWebhook(b, body, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	select {
	case msg := <-sent:
		if msg.Phone != "5511999999999@s.whatsapp.net" {
			t.Fatalf("phone = %q", msg.Phone)
		}
		if !strings.Contains(msg.Body, "Pong") {
			t.Fatalf("body = %q", msg.Body)
		}
		if msg.ContextInfo == nil || msg.ContextInfo.StanzaID != "MSG1" {
			t.Fatalf("expected quoted reply, got %+v", msg.ContextInfo)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no outbound message")
	}
}

func TestWebhookDeduplicates(t *testing.T) {
	b, sent := newTestBot(t, "")
	body := webhookBody("MSG2")

	doWebhook(b, body, "")
	select {
	case <-sent:
	case <-time.After(3 * time.Second):
		t.Fatal("no outbound message for first delivery")
	}

	rec := doWebhook(b, body, "")
	if !strings.Contains(rec.Body.String(), `"duplicate":true`) {
		t.Fatalf("expected duplicate response, got %s", rec.Body.String())
	}
	select {
	case msg := <-sent:
		t.Fatalf("duplicate produced a message: %+v", msg)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestWebhookHMAC(t *testing.T) {
	b, sent := newTestBot(t, "top-secret")
	body := webhookBody("MSG3")

	rec := doWebhook(b, body, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing signature status = %d", rec.Code)
	}

	rec = doWebhook(b, body, sign(body, "top-secret"))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid signature status = %d, body = %s", rec.Code, rec.Body.String())
	}
	select {
	case <-sent:
	case <-time.After(3 * time.Second):
		t.Fatal("no outbound message")
	}
}

func TestRateLimiter(t *testing.T) {
	l := newRateLimiter()
	if !l.Allow("k", 2, 2) || !l.Allow("k", 2, 2) {
		t.Fatal("burst should be allowed")
	}
	if l.Allow("k", 2, 2) {
		t.Fatal("third call should be limited")
	}
	if !l.Allow("other", 2, 2) {
		t.Fatal("separate key should not be limited")
	}
	if !l.Allow("disabled", 0, 0) {
		t.Fatal("zero rate should disable the limit")
	}
}

func TestCooldown(t *testing.T) {
	c := newCooldown(50 * time.Millisecond)
	if !c.Allow("k") {
		t.Fatal("first call should pass")
	}
	if c.Allow("k") {
		t.Fatal("second call should be blocked")
	}
	time.Sleep(60 * time.Millisecond)
	if !c.Allow("k") {
		t.Fatal("call after window should pass")
	}
}
