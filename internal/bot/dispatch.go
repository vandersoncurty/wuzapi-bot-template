package bot

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	aisvc "github.com/vandersoncurty/wuzapi-bot-template/internal/ai"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/perms"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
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
		// Not a command. Check if this is a reply to an AI message.
		if ev.Message.QuoteID() != "" {
			if b.isReplyToAI(ctx, chatJID, ev.Message.QuoteID()) {
				_ = b.handleAIReply(ctx, chatJID, isGroup, user, ev)
			}
			return
		}
		// Not a command. If the bot was mentioned, forward to AI.
		if b.isMentioned(ev) && b.settings.GetBool(ctx, "ai.enabled", chatJID) {
			_ = b.handleMention(ctx, chatJID, isGroup, user, ev)
		}
		return
	}

	chatRef := perms.ChatRef{JID: chatJID, IsGroup: isGroup}
	decision, _ := b.perms.Authorize(ctx, chatRef, user)
	if !decision.Allowed {
		b.log.Info("command denied",
			"chat", chatJID, "user", strings.Join(user.JIDs, ","), "command", command, "reason", decision.Reason)
		b.notifyDenied(ctx, chatJID, user, ev.Info.ID, ev.Info.Sender)
		return
	}

	rate := b.settings.GetInt(ctx, "bot.rate_limit_per_minute", chatJID)
	rateKey := chatJID + "|" + user.JID
	if !b.limiter.Allow(rateKey, rate, rate) {
		if b.cooldown.Allow("rate:" + rateKey) {
			_, _ = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender, "⏳ Muitas mensagens em pouco tempo. Aguarde um instante.")
		}
		return
	}

	mod, found := b.registry.Lookup(command)
	if !found {
		_, _ = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender,
			fmt.Sprintf("Comando `%s%s` não encontrado. Use `%shelp`.", prefix, command, prefix))
		return
	}
	if !b.settings.GetBool(ctx, module.EnabledKey(mod.ID()), "") {
		_, _ = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender,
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
			_, _ = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender, msg)
			b.log.Info("command rejected", "module", mod.ID(), "duration_ms", elapsed.Milliseconds(), "error", err)
			return
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			b.log.Warn("command timed out", "module", mod.ID(), "duration_ms", elapsed.Milliseconds())
			return
		}
		b.log.Error("command failed", "module", mod.ID(), "duration_ms", elapsed.Milliseconds(), "error", err)
		_, _ = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender, "⚠️ Ocorreu um erro ao executar o comando.")
		return
	}
	if resp == nil || strings.TrimSpace(resp.Text) == "" {
		return
	}

	var msgID string
	var sendErr error
	if resp.Quote {
		msgID, sendErr = b.Reply(ctx, chatJID, ev.Info.ID, ev.Info.Sender, resp.Text)
		_ = b.store.AppendAIMessage(ctx, store.AIMessage{
			ChatJID:     chatJID,
			SenderJID:   user.JID,
			SenderName:  ev.Info.PushName,
			WAMessageID: msgID,
			Role:        "assistant",
			Content:     resp.Text,
		})
	} else {
		msgID, sendErr = b.Send(ctx, chatJID, resp.Text)
		_ = b.store.AppendAIMessage(ctx, store.AIMessage{
			ChatJID:     chatJID,
			SenderJID:   user.JID,
			SenderName:  ev.Info.PushName,
			WAMessageID: msgID,
			Role:        "assistant",
			Content:     resp.Text,
		})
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
	_, _ = b.Reply(ctx, chatJID, messageID, participant,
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

// isMentioned reports whether the bot was mentioned in the message.
// Compares the numeric part of JIDs to handle different WuzAPI formats
// (e.g. @s.whatsapp.net, @lid, :device suffixes like :88, :53).
// Checks sender JIDs, mentions field, and message text for @mentions.
func (b *Bot) isMentioned(ev *wa.Event) bool {
	if b.botJID == "" {
		b.log.Warn("bot mention disabled: BOT_JID not configured. Set BOT_JID env var to enable @mentions.", "chat", ev.Info.Chat)
		return false
	}
	botNum := botJIDNumber(b.botJID)
	if botNum == "" {
		b.log.Debug("bot mention check skipped: could not extract bot number from BOT_JID", "chat", ev.Info.Chat, "bot_jid", b.botJID)
		return false
	}

	// Check all sender JIDs from the event info
	senderJIDs := uniqueNonEmpty(ev.Info.Sender, ev.Info.SenderAlt, ev.Info.RecipientAlt)
	for _, sj := range senderJIDs {
		if jidNum(botNum, sj) {
			b.log.Debug("bot mentioned via sender JID", "chat", ev.Info.Chat, "sender", sj)
			return true
		}
	}

	// Check mentions in message context (ContextInfo.MentionedJID)
	for _, m := range ev.Message.Mentions() {
		if jidNum(botNum, m) {
			b.log.Debug("bot mentioned via mentions field", "chat", ev.Info.Chat, "mention", m)
			return true
		}
	}

	// Match @<full jid> or @<number> anywhere in the text
	text := strings.TrimSpace(ev.Message.Text())
	for _, prefix := range []string{"@" + b.botJID, "@" + botNum} {
		if strings.Contains(text, prefix) {
			b.log.Debug("bot mentioned via text contains", "chat", ev.Info.Chat, "prefix", prefix, "text", text)
			return true
		}
	}
	return false
}

// jidNum compares two JIDs by their numeric part, ignoring domain and device suffix.
// e.g. "5511999999999@s.whatsapp.net" matches "5511999999999:88@lid" or "5511999999999.0:88@lid".
func jidNum(botNum, jid string) bool {
	num := botJIDNumber(jid)
	return num != "" && num == botNum
}

// botJIDNumber extracts the numeric part of a JID, stripping domain, device suffixes,
// and .0 decimal suffixes (e.g. 5511999999999.0:88@lid → 5511999999999).
func botJIDNumber(jid string) string {
	if i := strings.IndexByte(jid, '@'); i > 0 {
		jid = jid[:i]
	}
	// Strip device suffix like :88 or :53
	if j := strings.LastIndexByte(jid, ':'); j > 0 {
		jid = jid[:j]
	}
	// Strip .0 decimal suffix from phone numbers (e.g. 5511999999999.0 → 5511999999999)
	if strings.HasSuffix(jid, ".0") {
		jid = jid[:len(jid)-2]
	}
	return jid
}

// handleMention forwards a mention to the AI with the module catalog.
func (b *Bot) handleMention(ctx context.Context, chatJID string, isGroup bool, user perms.UserRef, ev *wa.Event) error {
	text := ev.Message.Text()

	// Remove the mention prefix from the text (anywhere in the text).
	botJIDFull := "@" + b.botJID
	botNum := botJIDNumber(b.botJID)
	botNumPrefix := "@" + botNum
	text = strings.ReplaceAll(text, botJIDFull, "")
	text = strings.ReplaceAll(text, botNumPrefix, "")
	text = strings.TrimSpace(text)

	// Remove any @mentions to prevent notifying people via WuzAPI.
	text = stripMentions(text)

	if text == "" {
		text = "Olá!"
	}

	result, err := b.ai.Chat(ctx, aisvc.ChatRequest{
		ChatID:        chatJID,
		IsGroup:       isGroup,
		SenderJID:     user.JID,
		SenderName:    ev.Info.PushName,
		MessageID:     ev.Info.ID,
		Prompt:        text,
		ModuleCatalog: b.registry.ModuleCatalog(),
	})
	if err != nil {
		switch {
		case errors.Is(err, aisvc.ErrNotConfigured):
			_, _ = b.Reply(ctx, chatJID, ev.Info.ID, "", "IA não configurada. Defina AI_API_KEY no ambiente.")
		case errors.Is(err, aisvc.ErrDisabled):
			// Silently ignore; AI is disabled.
		case errors.Is(err, aisvc.ErrRateLimited):
			_, _ = b.Reply(ctx, chatJID, ev.Info.ID, "", "Limite de requisições da IA atingido. Aguarde um pouco e tente novamente.")
		default:
			b.log.Error("AI mention failed", "chat", chatJID, "error", err)
			_, _ = b.Reply(ctx, chatJID, ev.Info.ID, "", "⚠️ Não consegui processar sua menção agora.")
		}
		return err
	}
	if result == nil || strings.TrimSpace(result.Content) == "" {
		return nil
	}
	msgID, err := b.Reply(ctx, chatJID, ev.Info.ID, "", result.Content)
	if err != nil {
		return err
	}
	_ = b.store.AppendAIMessage(ctx, store.AIMessage{
		ChatJID:     chatJID,
		SenderJID:   user.JID,
		SenderName:  ev.Info.PushName,
		WAMessageID: msgID,
		Role:        "assistant",
		Content:     result.Content,
	})
	return nil
}

// stripMentions removes @mentions from text to prevent WuzAPI from
// notifying people when the AI replies with mentions in the text.
func stripMentions(text string) string {
	// Remove @<number>@s.whatsapp.net
	re := regexp.MustCompile(`@\d+@s\.whatsapp\.net`)
	text = re.ReplaceAllString(text, "")
	// Remove @<number>@lid
	re = regexp.MustCompile(`@\d+@lid`)
	text = re.ReplaceAllString(text, "")
	// Remove @<number> (bare mention)
	re = regexp.MustCompile(`@\d{8,}`)
	text = re.ReplaceAllString(text, "")
	return strings.TrimSpace(text)
}

// isReplyToAI checks whether the quoted message was sent by the AI.
// Tries exact match first, then falls back to searching any chat for the
// same wa_message_id (WuzAPI may use different IDs for sent vs received messages).
func (b *Bot) isReplyToAI(ctx context.Context, chatJID, quoteID string) bool {
	// Try exact match first
	msg, err := b.store.GetAIMessageByWAMessageID(ctx, chatJID, quoteID)
	if err != nil {
		b.log.Warn("failed to check reply target (exact)", "chat", chatJID, "quote", quoteID, "error", err)
	} else if msg != nil && msg.Role == "assistant" {
		b.log.Debug("reply to AI confirmed (exact match)", "chat", chatJID, "quote", quoteID)
		return true
	}

	// Fallback: search any chat for this wa_message_id
	msg, err = b.store.GetAIMessageByWAMessageIDAnyChat(ctx, quoteID)
	if err != nil {
		b.log.Warn("failed to check reply target (any chat)", "chat", chatJID, "quote", quoteID, "error", err)
		return false
	}
	if msg != nil && msg.Role == "assistant" {
		b.log.Debug("reply to AI confirmed (any chat match)", "chat", chatJID, "quote", quoteID, "found_chat", msg.ChatJID)
		return true
	}

	b.log.Debug("reply target not found in AI messages", "chat", chatJID, "quote", quoteID)
	return false
}

// handleAIReply forwards a reply to an AI message to the AI for continuation.
func (b *Bot) handleAIReply(ctx context.Context, chatJID string, isGroup bool, user perms.UserRef, ev *wa.Event) error {
	if !b.ai.Configured() {
		_, _ = b.Reply(ctx, chatJID, ev.Info.ID, "", "IA não configurada. Defina AI_API_KEY no ambiente.")
		return nil
	}
	if !b.ai.Enabled(ctx, chatJID) {
		_, _ = b.Reply(ctx, chatJID, ev.Info.ID, "", "IA desativada neste chat. Use `/ai on` para ativar.")
		return nil
	}

	text := strings.TrimSpace(ev.Message.Text())
	if text == "" {
		return nil
	}

	// Remove any @mentions to prevent notifying people via WuzAPI.
	text = stripMentions(text)
	if text == "" {
		return nil
	}

	// If the reply starts with a command prefix, tell the user to use commands
	// without replying to AI messages.
	prefix := b.settings.Get(ctx, "bot.command_prefix", chatJID)
	if prefix == "" {
		prefix = "/"
	}
	if strings.HasPrefix(text, prefix) {
		_, _ = b.Reply(ctx, chatJID, ev.Info.ID, "",
			"Use comandos sem responder a mensagens da IA. Digite o comando diretamente, por exemplo:\n"+prefix+"ping")
		return nil
	}

	result, err := b.ai.Chat(ctx, aisvc.ChatRequest{
		ChatID:        chatJID,
		IsGroup:       isGroup,
		SenderJID:     user.JID,
		SenderName:    ev.Info.PushName,
		MessageID:     ev.Info.ID,
		Prompt:        text,
		ModuleCatalog: b.registry.ModuleCatalog(),
	})
	if err != nil {
		switch {
		case errors.Is(err, aisvc.ErrNotConfigured):
			_, _ = b.Reply(ctx, chatJID, ev.Info.ID, "", "IA não configurada. Defina AI_API_KEY no ambiente.")
		case errors.Is(err, aisvc.ErrDisabled):
			_, _ = b.Reply(ctx, chatJID, ev.Info.ID, "", "IA desativada neste chat. Use `/ai on` para ativar.")
		case errors.Is(err, aisvc.ErrRateLimited):
			_, _ = b.Reply(ctx, chatJID, ev.Info.ID, "", "Limite de requisições da IA atingido. Aguarde um pouco e tente novamente.")
		default:
			b.log.Error("AI reply failed", "chat", chatJID, "error", err)
			_, _ = b.Reply(ctx, chatJID, ev.Info.ID, "", "⚠️ Não consegui processar sua resposta agora.")
		}
		return err
	}
	if result == nil || strings.TrimSpace(result.Content) == "" {
		return nil
	}
	msgID, err := b.Reply(ctx, chatJID, ev.Info.ID, "", result.Content)
	if err != nil {
		return err
	}
	_ = b.store.AppendAIMessage(ctx, store.AIMessage{
		ChatJID:     chatJID,
		SenderJID:   user.JID,
		SenderName:  ev.Info.PushName,
		WAMessageID: msgID,
		Role:        "assistant",
		Content:     result.Content,
	})
	return nil
}
