package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/perms"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/wa"
)

func (b *Bot) handle(j job) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	ev := j.event
	chatJID := ev.Info.Chat
	isGroup := ev.Info.IsGroup || wa.IsGroupChat(chatJID)

	senderJIDs := uniqueNonEmpty(ev.Info.Sender, ev.Info.SenderAlt)
	if len(senderJIDs) == 0 {
		b.log.Warn("message without sender", "chat", chatJID, "message_id", ev.Info.ID)
		return
	}
	user := perms.NewUserRef(senderJIDs...)

	title := ""
	if isGroup {
		if t, err := b.perms.GroupTitle(ctx, chatJID); err == nil {
			title = t
		} else {
			b.log.Debug("group title unavailable", "chat", chatJID, "error", err)
		}
	}
	if err := b.store.UpsertChat(ctx, chatJID, isGroup, ev.Info.PushName, title); err != nil {
		b.log.Warn("failed to upsert chat", "chat", chatJID, "error", err)
	}

	prefix := b.settings.Get(ctx, "bot.command_prefix", chatJID)
	if prefix == "" {
		prefix = "/"
	}
	command, args, ok := wa.Command(ev.Message.Text(), prefix)
	if !ok {
		return // Not a command; the bot stays silent.
	}

	chatRef := perms.ChatRef{JID: chatJID, IsGroup: isGroup}
	decision, _ := b.perms.Authorize(ctx, chatRef, user)
	if !decision.Allowed {
		b.log.Info("command denied",
			"chat", chatJID, "user", strings.Join(user.JIDs, ","), "command", command, "reason", decision.Reason)
		b.notifyDenied(ctx, chatJID, user, ev.Info.ID, ev.Info.Sender)
		return
	}

	// Role-based permission check for the specific module action.
	action := "use_module:" + command
	allowed, reason, err := b.perms.AuthorizeAction(ctx, user, action)
	if err != nil {
		b.log.Warn("role authorization error", "chat", chatJID, "user", user.JID, "action", action, "error", err)
		_ = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender, "⚠️ Ocorreu um erro ao verificar permissões.")
		return
	}
	if !allowed {
		b.log.Info("module action denied",
			"chat", chatJID, "user", strings.Join(user.JIDs, ","), "command", command, "reason", reason)
		b.notifyDenied(ctx, chatJID, user, ev.Info.ID, ev.Info.Sender)
		return
	}

	rate := b.settings.GetInt(ctx, "bot.rate_limit_per_minute", chatJID)
	rateKey := chatJID + "|" + user.JID
	if !b.limiter.Allow(rateKey, rate, rate) {
		if b.cooldown.Allow("rate:" + rateKey) {
			_ = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender, "⏳ Muitas mensagens em pouco tempo. Aguarde um instante.")
		}
		return
	}

	mod, found := b.registry.Lookup(command)
	if !found {
		_ = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender,
			fmt.Sprintf("Comando `%s%s` não encontrado. Use `%shelp`.", prefix, command, prefix))
		return
	}
	if !b.settings.GetBool(ctx, module.EnabledKey(mod.ID()), "") {
		_ = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender,
			fmt.Sprintf("O módulo *%s* está desativado.", mod.Name()))
		return
	}

	isGroupAdmin := false
	if isGroup {
		ok, err := b.perms.IsGroupAdmin(ctx, chatJID, user)
		if err != nil {
			b.log.Debug("group admin check failed", "chat", chatJID, "error", err)
		}
		isGroupAdmin = ok
	}

	mctx := &module.Context{
		Ctx: ctx,
		Bot: b,
		Chat: module.Chat{
			JID:     chatJID,
			IsGroup: isGroup,
			Title:   title,
		},
		Sender: module.Sender{
			JIDs:         user.JIDs,
			JID:          user.JID,
			Name:         ev.Info.PushName,
			IsBotAdmin:   b.perms.IsBotAdmin(user),
			IsGroupAdmin: isGroupAdmin,
		},
		Command:   command,
		Args:      args,
		Text:      ev.Message.Text(),
		Mentions:  ev.Message.Mentions(),
		MessageID: ev.Info.ID,
		Services:  b.services,
		Log:       b.log.With("chat", chatJID, "command", command),
	}

	started := time.Now()
	resp, err := mod.Run(mctx)
	elapsed := time.Since(started)

	if err != nil {
		if msg, ok := module.AsUserError(err); ok {
			_ = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender, msg)
			b.log.Info("command rejected", "module", mod.ID(), "duration_ms", elapsed.Milliseconds(), "error", err)
			return
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			b.log.Warn("command timed out", "module", mod.ID(), "duration_ms", elapsed.Milliseconds())
			return
		}
		b.log.Error("command failed", "module", mod.ID(), "duration_ms", elapsed.Milliseconds(), "error", err)
		_ = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender, "⚠️ Ocorreu um erro ao executar o comando.")
		return
	}
	if resp == nil || strings.TrimSpace(resp.Text) == "" {
		return
	}

	var sendErr error
	if resp.Quote {
		sendErr = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender, resp.Text)
	} else {
		sendErr = b.Send(ctx, chatJID, resp.Text)
	}
	if sendErr != nil {
		b.log.Error("failed to send response", "chat", chatJID, "module", mod.ID(), "error", sendErr)
	}
	b.log.Info("command handled",
		"module", mod.ID(), "chat", chatJID, "user", user.JID,
		"duration_ms", elapsed.Milliseconds(), "allowed_by", decision.Reason)
}

func (b *Bot) notifyDenied(ctx context.Context, chatJID string, user perms.UserRef, messageID, participant string) {
	if !b.settings.GetBool(ctx, "bot.denied_notice", chatJID) {
		return
	}
	if !b.cooldown.Allow("denied:" + chatJID + "|" + user.JID) {
		return
	}
	_ = b.Reply(ctx, chatJID, messageID, participant,
		"⛔ Você não tem permissão para usar este bot. Fale com o administrador.")
}

func uniqueNonEmpty(values ...string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
