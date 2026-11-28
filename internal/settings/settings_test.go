package settings

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
)

func testService(t *testing.T) (*Service, *Registry) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	reg := NewRegistry()
	reg.MustRegister(
		Def{Key: "bot.name", Type: TypeString, Default: "Bot", Level: LevelBot},
		Def{Key: "bot.rate", Type: TypeInt, Default: "10", Level: LevelBot, Min: 0, Max: 100, Bounded: true},
		Def{Key: "chat.flag", Type: TypeBool, Default: "true", Level: LevelChat},
		Def{Key: "chat.group_only", Type: TypeBool, Default: "true", Level: LevelChat, GroupOnly: true},
		Def{Key: "chat.dm_only", Type: TypeBool, Default: "true", Level: LevelChat, DMOnly: true},
		Def{Key: "chat.mode", Type: TypeEnum, Default: "a", Level: LevelChat, Options: []string{"a", "b"}},
	)
	return NewService(st, reg), reg
}

func TestDefaultsAndPrecedence(t *testing.T) {
	svc, _ := testService(t)
	ctx := context.Background()

	if got := svc.Get(ctx, "bot.name", ""); got != "Bot" {
		t.Fatalf("default = %q", got)
	}
	if err := svc.Set(ctx, "bot.name", "", "Global Bot"); err != nil {
		t.Fatal(err)
	}
	if got := svc.Get(ctx, "bot.name", "chat@g.us"); got != "Global Bot" {
		t.Fatalf("global = %q", got)
	}
	if err := svc.Set(ctx, "chat.flag", "chat@g.us", "false"); err != nil {
		t.Fatal(err)
	}
	if got := svc.GetBool(ctx, "chat.flag", "chat@g.us"); got {
		t.Fatal("chat override was not applied")
	}
	if got := svc.GetBool(ctx, "chat.flag", "other@g.us"); !got {
		t.Fatal("default should apply to other chats")
	}
	if err := svc.Unset(ctx, "chat.flag", "chat@g.us"); err != nil {
		t.Fatal(err)
	}
	if got := svc.GetBool(ctx, "chat.flag", "chat@g.us"); !got {
		t.Fatal("unset did not restore the default")
	}
}

func TestValidation(t *testing.T) {
	svc, _ := testService(t)
	ctx := context.Background()

	if err := svc.Set(ctx, "bot.rate", "", "500"); err == nil {
		t.Fatal("expected range error")
	}
	if err := svc.Set(ctx, "chat.mode", "chat@g.us", "z"); err == nil {
		t.Fatal("expected enum error")
	}
	if err := svc.Set(ctx, "chat.flag", "chat@g.us", "maybe"); err == nil {
		t.Fatal("expected bool error")
	}
	if err := svc.Set(ctx, "missing", "", "x"); err == nil {
		t.Fatal("expected unknown key error")
	}
	if err := svc.Set(ctx, "chat.flag", "chat@g.us", "on"); err != nil {
		t.Fatal(err)
	}
	if got := svc.Get(ctx, "chat.flag", "chat@g.us"); got != "true" {
		t.Fatalf("normalized = %q", got)
	}
}

func TestEffectiveChatFiltersByContext(t *testing.T) {
	svc, _ := testService(t)
	ctx := context.Background()

	group, err := svc.EffectiveChat(ctx, "g@g.us", true)
	if err != nil {
		t.Fatal(err)
	}
	dm, err := svc.EffectiveChat(ctx, "u@s.whatsapp.net", false)
	if err != nil {
		t.Fatal(err)
	}

	if !hasKey(group, "chat.group_only") || hasKey(group, "chat.dm_only") {
		t.Fatal("group filtering is wrong")
	}
	if !hasKey(dm, "chat.dm_only") || hasKey(dm, "chat.group_only") {
		t.Fatal("dm filtering is wrong")
	}
	if !hasKey(group, "bot.name") {
		t.Fatal("bot-level settings should be visible in chat views")
	}
}

func hasKey(items []Effective, key string) bool {
	for _, item := range items {
		if item.Def.Key == key {
			return true
		}
	}
	return false
}
