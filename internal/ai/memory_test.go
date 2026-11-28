package ai

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/config"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
)

func testService(t *testing.T) (*Service, *settings.Service) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	reg := settings.NewRegistry()
	reg.MustRegister(
		settings.Def{Key: "ai.memory.chat.max_facts", Type: settings.TypeInt, Default: "100", Level: settings.LevelChat},
		settings.Def{Key: "ai.memory.participant.max_facts", Type: settings.TypeInt, Default: "20", Level: settings.LevelChat},
		settings.Def{Key: "ai.memory.dm.max_facts", Type: settings.TypeInt, Default: "100", Level: settings.LevelChat},
		settings.Def{Key: "ai.memory.participant.enabled", Type: settings.TypeBool, Default: "true", Level: settings.LevelChat},
		settings.Def{Key: "ai.memory.enabled", Type: settings.TypeBool, Default: "true", Level: settings.LevelChat},
	)
	set := settings.NewService(st, reg)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc, err := New(config.AIConfig{BaseURL: "http://localhost", Model: "test"}, st, set, log, false, "")
	if err != nil {
		t.Fatal(err)
	}
	return svc, set
}

func TestDocumentGroup(t *testing.T) {
	svc, _ := testService(t)
	ctx := context.Background()
	group := "120363@g.us"
	user := "5511@s.whatsapp.net"
	other := "5522@s.whatsapp.net"

	if err := svc.SetPersonality(ctx, group, true, "Seja breve e direto."); err != nil {
		t.Fatal(err)
	}
	_, _ = svc.AddFact(ctx, group, true, ScopeChat, "", "O grupo fala sobre Go.")
	_, _ = svc.AddFact(ctx, group, true, ScopeParticipant, user, "Prefere exemplos de código.")
	_, _ = svc.AddFact(ctx, group, true, ScopeParticipant, other, "Fato do outro.")

	doc, err := svc.DocumentFor(ctx, group, true, user, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Personality", "Seja breve", "# Chat", "O grupo fala sobre Go.", "## " + user, "Prefere exemplos", "Fato do outro."} {
		if !strings.Contains(doc, want) {
			t.Fatalf("document missing %q:\n%s", want, doc)
		}
	}
	if !strings.HasPrefix(doc, "# Personality\n") {
		t.Fatalf("personality must be the first block:\n%s", doc)
	}

	own, err := svc.DocumentFor(ctx, group, true, user, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(own, "Fato do outro.") {
		t.Fatalf("viewer should not see another participant's memory:\n%s", own)
	}
	if !strings.Contains(own, "Prefere exemplos") {
		t.Fatalf("viewer should see own memory:\n%s", own)
	}
}

func TestFactCap(t *testing.T) {
	svc, set := testService(t)
	ctx := context.Background()
	group := "120363@g.us"

	if err := set.Set(ctx, "ai.memory.chat.max_facts", group, "2"); err != nil {
		t.Fatal(err)
	}
	for _, fact := range []string{"um", "dois", "três"} {
		if _, err := svc.AddFact(ctx, group, true, ScopeChat, "", fact); err != nil {
			t.Fatal(err)
		}
	}
	facts, err := svc.RecentFacts(ctx, ScopeChat, group, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 2 {
		t.Fatalf("facts = %d, want 2", len(facts))
	}
	if facts[0].Fact != "dois" || facts[1].Fact != "três" {
		t.Fatalf("oldest fact was not trimmed: %+v", facts)
	}
}

func TestDocumentDM(t *testing.T) {
	svc, _ := testService(t)
	ctx := context.Background()
	user := "5511@s.whatsapp.net"

	if err := svc.SetPersonality(ctx, user, false, "Fale em português."); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddFact(ctx, user, false, ScopeDM, user, "Fuso: America/Sao_Paulo."); err != nil {
		t.Fatal(err)
	}
	doc, err := svc.DocumentFor(ctx, user, false, user, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc, "# Facts") || !strings.Contains(doc, "Fuso: America/Sao_Paulo.") {
		t.Fatalf("dm document incomplete:\n%s", doc)
	}
	if strings.Contains(doc, "# Chat") {
		t.Fatalf("dm document must not contain group section:\n%s", doc)
	}
	if !strings.HasPrefix(doc, "# Personality\n") {
		t.Fatalf("personality must be the first block:\n%s", doc)
	}
}

func TestScopeValidation(t *testing.T) {
	svc, _ := testService(t)
	ctx := context.Background()
	if _, err := svc.AddFact(ctx, "5511@s.whatsapp.net", false, ScopeChat, "", "x"); err == nil {
		t.Fatal("chat scope must fail in DM")
	}
	if _, err := svc.AddFact(ctx, "5511@s.whatsapp.net", false, ScopeParticipant, "5511", "x"); err == nil {
		t.Fatal("participant scope must fail in DM")
	}
	if _, err := svc.AddFact(ctx, "", false, ScopeDM, "", "x"); err == nil {
		t.Fatal("dm scope requires an id")
	}
}

func TestSplitFactLine(t *testing.T) {
	kind, fact := splitFactLine("CHAT: o grupo usa Docker")
	if kind != "CHAT" || fact != "o grupo usa Docker" {
		t.Fatalf("got %q %q", kind, fact)
	}
	kind, fact = splitFactLine("user: prefere Go")
	if kind != "USER" || fact != "prefere Go" {
		t.Fatalf("got %q %q", kind, fact)
	}
	if kind, _ := splitFactLine("NONE"); kind != "" {
		t.Fatalf("unexpected kind %q", kind)
	}
}
