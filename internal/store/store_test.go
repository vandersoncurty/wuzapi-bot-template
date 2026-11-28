package store

import (
	"context"
	"path/filepath"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestMigrationsAreIdempotent(t *testing.T) {
	st := testStore(t)
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(1) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("migrations = %d, want 2", n)
	}
}

func TestDedupe(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	fresh, err := st.MarkProcessed(ctx, "chat:1")
	if err != nil || !fresh {
		t.Fatalf("first mark: fresh=%v err=%v", fresh, err)
	}
	fresh, err = st.MarkProcessed(ctx, "chat:1")
	if err != nil || fresh {
		t.Fatalf("second mark: fresh=%v err=%v", fresh, err)
	}
}

func TestChats(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	if err := st.UpsertChat(ctx, "g@g.us", true, "", "Group"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertChat(ctx, "g@g.us", true, "", "Group 2"); err != nil {
		t.Fatal(err)
	}
	chat, err := st.GetChat(ctx, "g@g.us")
	if err != nil || chat == nil {
		t.Fatalf("get chat: %v %v", chat, err)
	}
	if !chat.IsGroup || chat.Title != "Group 2" {
		t.Fatalf("unexpected chat: %+v", chat)
	}
	if err := st.UpsertChat(ctx, "u@s.whatsapp.net", false, "Ana", ""); err != nil {
		t.Fatal(err)
	}
	chats, err := st.ListChats(ctx, 10, 0)
	if err != nil || len(chats) != 2 {
		t.Fatalf("list chats: %v %v", chats, err)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	if err := st.SetSetting(ctx, "bot", "", "key", "value"); err != nil {
		t.Fatal(err)
	}
	v, ok, err := st.GetSetting(ctx, "bot", "", "key")
	if err != nil || !ok || v != "value" {
		t.Fatalf("get: %q %v %v", v, ok, err)
	}
	if err := st.DeleteSetting(ctx, "bot", "", "key"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.GetSetting(ctx, "bot", "", "key"); ok {
		t.Fatal("expected setting to be deleted")
	}
}

func TestPolicyRoundTrip(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	p := Policy{
		Scope: "chat", ScopeID: "g@g.us",
		AllowMode: "users", AllowUsers: []string{"u@s.whatsapp.net"},
		DenyMode: "none",
	}
	if err := st.SetPolicy(ctx, p, "admin"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := st.GetPolicy(ctx, "chat", "g@g.us")
	if err != nil || !ok {
		t.Fatalf("get policy: %v %v", ok, err)
	}
	if got.AllowMode != "users" || len(got.AllowUsers) != 1 || got.UpdatedBy != "admin" {
		t.Fatalf("unexpected policy: %+v", got)
	}
	if err := st.DeletePolicy(ctx, "chat", "g@g.us"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.GetPolicy(ctx, "chat", "g@g.us"); ok {
		t.Fatal("expected policy to be deleted")
	}
}

func TestMemoryFactsAndTrim(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	for _, fact := range []string{"one", "two", "three"} {
		inserted, err := st.AddFact(ctx, "chat", "g@g.us", fact)
		if err != nil || !inserted {
			t.Fatalf("add %s: %v %v", fact, inserted, err)
		}
	}
	if inserted, _ := st.AddFact(ctx, "chat", "g@g.us", "one"); inserted {
		t.Fatal("duplicate fact inserted")
	}
	if err := st.TrimFacts(ctx, "chat", "g@g.us", 2); err != nil {
		t.Fatal(err)
	}
	facts, err := st.ListFacts(ctx, "chat", "g@g.us", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 2 || facts[0].Fact != "two" || facts[1].Fact != "three" {
		t.Fatalf("unexpected facts: %+v", facts)
	}
	if err := st.SetMemoryPersonality(ctx, "chat", "g@g.us", "seja breve"); err != nil {
		t.Fatal(err)
	}
	if p, ok, _ := st.GetMemoryPersonality(ctx, "chat", "g@g.us"); !ok || p != "seja breve" {
		t.Fatalf("personality = %q ok=%v", p, ok)
	}
}

func TestDeleteChatCascades(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	if err := st.UpsertChat(ctx, "g@g.us", true, "", "G"); err != nil {
		t.Fatal(err)
	}
	_, _ = st.AddFact(ctx, "chat", "g@g.us", "group fact")
	_, _ = st.AddFact(ctx, "participant", "g@g.us|u@s.whatsapp.net", "user fact")
	_ = st.SetSetting(ctx, "chat", "g@g.us", "ai.enabled", "false")
	_ = st.AppendAIMessage(ctx, AIMessage{ChatJID: "g@g.us", Role: "user", Content: "hi"})

	if err := st.DeleteChat(ctx, "g@g.us"); err != nil {
		t.Fatal(err)
	}
	if chat, _ := st.GetChat(ctx, "g@g.us"); chat != nil {
		t.Fatal("chat not deleted")
	}
	if n, _ := st.CountFacts(ctx, "chat", "g@g.us"); n != 0 {
		t.Fatalf("chat facts remain: %d", n)
	}
	if n, _ := st.CountFacts(ctx, "participant", "g@g.us|u@s.whatsapp.net"); n != 0 {
		t.Fatalf("participant facts remain: %d", n)
	}
}
