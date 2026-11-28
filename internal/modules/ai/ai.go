// Package ai implements /ai, including prompt, status and memory commands.
package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	aisvc "github.com/vandersoncurty/wuzapi-bot-template/internal/ai"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
)

const maxMessage = 3500

// Module is the AI command.
type Module struct{}

// New returns the module.
func New() *Module { return &Module{} }

// ID implements module.Module.
func (m *Module) ID() string { return "ai" }

// Name implements module.Module.
func (m *Module) Name() string { return "AI" }

// Description implements module.Module.
func (m *Module) Description() string {
	return "Talks to an OpenAI-compatible model with per-chat memory."
}

// Command implements module.Module.
func (m *Module) Command() string { return "ai" }

// Aliases implements module.Module.
func (m *Module) Aliases() []string { return []string{"ia"} }

// Usage implements module.Module.
func (m *Module) Usage() []string {
	return []string{
		"ai <pergunta>",
		"ai status",
		"ai on | off",
		"ai memory",
		"ai memory add <fato>",
		"ai memory add me <fato>",
		"ai memory clear | clear me | clear all",
		"ai memory share on|off",
		"ai personality [texto|clear]",
		"ai reset",
	}
}

// Settings implements module.Module.
func (m *Module) Settings() []settings.Def {
	return []settings.Def{
		{
			Key: "ai.enabled", Title: "AI enabled", Description: "Enable the AI command in this chat.",
			Type: settings.TypeBool, Default: "true", Level: settings.LevelChat,
		},
		{
			Key: "ai.model", Title: "Model", Description: "Model sent to the OpenAI-compatible provider.",
			Type: settings.TypeString, Default: "gpt-4o-mini", Level: settings.LevelBot,
		},
		{
			Key: "ai.max_tokens", Title: "Max tokens", Description: "Maximum tokens in the answer.",
			Type: settings.TypeInt, Default: "800", Level: settings.LevelBot, Min: 64, Max: 8192, Bounded: true,
		},
		{
			Key: "ai.temperature", Title: "Temperature", Description: "Sampling temperature (0 to 2).",
			Type: settings.TypeFloat, Default: "0.7", Level: settings.LevelBot, Min: 0, Max: 2, Bounded: true,
		},
		{
			Key: "ai.rate_limit_per_minute", Title: "AI rate limit", Description: "Max AI requests per minute per chat (0 disables).",
			Type: settings.TypeInt, Default: "40", Level: settings.LevelBot, Min: 0, Max: 1000, Bounded: true,
		},
		{
			Key: "ai.history.limit", Title: "History turns", Description: "How many stored turns are sent as context (0 disables).",
			Type: settings.TypeInt, Default: "20", Level: settings.LevelChat, Min: 0, Max: 100, Bounded: true,
		},
		{
			Key: "ai.history.retention_days", Title: "History retention", Description: "Days of conversation history kept in the database.",
			Type: settings.TypeInt, Default: "30", Level: settings.LevelBot, Min: 1, Max: 3650, Bounded: true,
		},
		{
			Key: "ai.memory.enabled", Title: "Memory enabled", Description: "Store and use facts in this chat. Personality is always kept.",
			Type: settings.TypeBool, Default: "true", Level: settings.LevelChat,
		},
		{
			Key: "ai.memory.auto", Title: "Automatic extraction", Description: "Extract facts automatically after the configured number of turns.",
			Type: settings.TypeBool, Default: "true", Level: settings.LevelChat,
		},
		{
			Key: "ai.memory.extract_every", Title: "Extraction interval", Description: "Extract facts every N exchanges.",
			Type: settings.TypeInt, Default: "3", Level: settings.LevelChat, Min: 1, Max: 50, Bounded: true,
		},
		{
			Key: "ai.memory.chat.max_facts", Title: "Group facts cap", Description: "Maximum shared facts stored per group.",
			Type: settings.TypeInt, Default: "100", Level: settings.LevelChat, GroupOnly: true, Min: 0, Max: 1000, Bounded: true,
		},
		{
			Key: "ai.memory.participant.enabled", Title: "Participant memory", Description: "Keep a smaller memory per participant inside groups.",
			Type: settings.TypeBool, Default: "true", Level: settings.LevelChat, GroupOnly: true,
		},
		{
			Key: "ai.memory.participant.max_facts", Title: "Participant facts cap", Description: "Maximum facts per participant in a group.",
			Type: settings.TypeInt, Default: "20", Level: settings.LevelChat, GroupOnly: true, Min: 0, Max: 200, Bounded: true,
		},
		{
			Key: "ai.memory.use_dm", Title: "Use DM memory", Description: "Allow the model to use a participant's DM memory in this group (requires consent in the DM).",
			Type: settings.TypeBool, Default: "false", Level: settings.LevelChat, GroupOnly: true,
		},
		{
			Key: "ai.memory.share_dm", Title: "Share DM memory", Description: "Allow this DM memory to be used in groups that also enabled it.",
			Type: settings.TypeBool, Default: "false", Level: settings.LevelChat, DMOnly: true,
		},
		{
			Key: "ai.memory.dm.max_facts", Title: "DM facts cap", Description: "Maximum facts stored per DM.",
			Type: settings.TypeInt, Default: "100", Level: settings.LevelChat, DMOnly: true, Min: 0, Max: 1000, Bounded: true,
		},
	}
}

// Run implements module.Module.
func (m *Module) Run(c *module.Context) (*module.Response, error) {
	if len(c.Args) == 0 {
		return &module.Response{Text: m.helpText()}, nil
	}

	switch strings.ToLower(c.Args[0]) {
	case "status", "config":
		return m.status(c)
	case "on", "ligar":
		return m.toggle(c, true)
	case "off", "desligar":
		return m.toggle(c, false)
	case "memory", "memoria", "memória":
		return m.memory(c, c.Args[1:])
	case "personality", "personalidade":
		return m.personality(c, c.Args[1:])
	case "reset", "limpar", "context", "contexto":
		return m.reset(c)
	case "help", "ajuda":
		return &module.Response{Text: m.helpText()}, nil
	default:
		return m.ask(c)
	}
}

func (m *Module) ask(c *module.Context) (*module.Response, error) {
	if !c.Services.AI.Configured() {
		return nil, module.Errorf("IA não configurada: defina `AI_API_KEY` no ambiente.")
	}
	if !c.Services.AI.Enabled(c.Ctx, c.Chat.JID) {
		return nil, module.Errorf("IA desativada neste chat. Um administrador pode usar `/ai on`.")
	}
	prompt := c.ArgsText()
	if prompt == "" {
		return nil, module.Errorf("uso: /ai <pergunta>")
	}

	ctx, cancel := context.WithTimeout(c.Ctx, 90*time.Second)
	defer cancel()

	result, err := c.Services.AI.Chat(ctx, aisvc.ChatRequest{
		ChatID:     c.Chat.JID,
		IsGroup:    c.Chat.IsGroup,
		SenderJID:  c.Sender.JID,
		SenderName: c.Sender.Name,
		MessageID:  c.MessageID,
		Prompt:     prompt,
	})
	if err != nil {
		switch {
		case errors.Is(err, aisvc.ErrNotConfigured):
			return nil, module.Errorf("IA não configurada: defina `AI_API_KEY` no ambiente.")
		case errors.Is(err, aisvc.ErrDisabled):
			return nil, module.Errorf("IA desativada neste chat.")
		case errors.Is(err, aisvc.ErrRateLimited):
			return nil, module.Errorf("Limite de requisições da IA atingido. Aguarde um pouco e tente novamente.")
		default:
			c.Log.Error("ai request failed", "chat", c.Chat.JID, "error", err)
			return nil, module.Errorf("Não consegui falar com a IA agora. Tente novamente em instantes.")
		}
	}
	return sendLong(c, result.Content)
}

func (m *Module) status(c *module.Context) (*module.Response, error) {
	model := c.Services.Settings.Get(c.Ctx, "ai.model", c.Chat.JID)
	enabled := c.Services.AI.Enabled(c.Ctx, c.Chat.JID)
	memory := c.Services.Settings.GetBool(c.Ctx, "ai.memory.enabled", c.Chat.JID)
	auto := c.Services.Settings.GetBool(c.Ctx, "ai.memory.auto", c.Chat.JID)
	history, _ := c.Services.Store.CountAIMessages(c.Ctx, c.Chat.JID)

	var b strings.Builder
	b.WriteString("*AI status*\n\n")
	fmt.Fprintf(&b, "• API: %s\n", yesNo(c.Services.AI.Configured()))
	fmt.Fprintf(&b, "• Modelo: `%s`\n", model)
	fmt.Fprintf(&b, "• Ativa neste chat: %s\n", yesNo(enabled))
	fmt.Fprintf(&b, "• Memória: %s (auto: %s)\n", yesNo(memory), yesNo(auto))
	fmt.Fprintf(&b, "• Histórico: %d turnos\n", history)
	fmt.Fprintf(&b, "• SOUL: `%s`\n", c.Services.AI.SoulSource())

	personality, _ := c.Services.AI.Personality(c.Ctx, c.Chat.JID, c.Chat.IsGroup)
	fmt.Fprintf(&b, "• Personalidade: %s\n", yesNo(strings.TrimSpace(personality) != ""))

	if c.Chat.IsGroup {
		chatFacts, _ := c.Services.AI.CountFacts(c.Ctx, aisvc.ScopeChat, c.Chat.JID)
		own, _ := c.Services.AI.CountFacts(c.Ctx, aisvc.ScopeParticipant, c.Chat.JID+"|"+c.Sender.JID)
		fmt.Fprintf(&b, "• Fatos do grupo: %d\n", chatFacts)
		fmt.Fprintf(&b, "• Seus fatos no grupo: %d\n", own)
		fmt.Fprintf(&b, "• Memória de participantes: %s\n",
			yesNo(c.Services.Settings.GetBool(c.Ctx, "ai.memory.participant.enabled", c.Chat.JID)))
	} else {
		own, _ := c.Services.AI.CountFacts(c.Ctx, aisvc.ScopeDM, c.Chat.JID)
		fmt.Fprintf(&b, "• Seus fatos: %d\n", own)
		fmt.Fprintf(&b, "• Compartilhar com grupos: %s\n",
			yesNo(c.Services.Settings.GetBool(c.Ctx, "ai.memory.share_dm", c.Chat.JID)))
	}
	return &module.Response{Text: strings.TrimSpace(b.String())}, nil
}

func (m *Module) toggle(c *module.Context, on bool) (*module.Response, error) {
	if err := requireAdmin(c); err != nil {
		return nil, err
	}
	value := "false"
	if on {
		value = "true"
	}
	if err := c.Services.Settings.Set(c.Ctx, "ai.enabled", c.Chat.JID, value); err != nil {
		return nil, err
	}
	_ = c.Services.Store.AppendAudit(c.Ctx, c.Sender.JID, "ai.toggle", c.Chat.JID, value)
	return &module.Response{Text: "✅ IA " + map[bool]string{true: "ativada", false: "desativada"}[on] + " neste chat."}, nil
}

func (m *Module) memory(c *module.Context, args []string) (*module.Response, error) {
	if len(args) == 0 {
		includeAll := c.Sender.IsBotAdmin
		viewer := c.Sender.JID
		if c.Sender.IsGroupAdmin && !c.Sender.IsBotAdmin {
			viewer = "" // group admins see the group memory but not participants
		}
		doc, err := c.Services.AI.DocumentFor(c.Ctx, c.Chat.JID, c.Chat.IsGroup, viewer, includeAll)
		if err != nil {
			return nil, err
		}
		return sendLong(c, "```\n"+doc+"```")
	}

	sub := strings.ToLower(args[0])
	switch sub {
	case "add", "adicionar":
		return m.memoryAdd(c, args[1:])
	case "clear", "limpar":
		return m.memoryClear(c, args[1:])
	case "share", "compartilhar":
		return m.memoryShare(c, args[1:])
	default:
		return nil, module.Errorf("uso: /ai memory [add|clear|share]")
	}
}

func (m *Module) memoryAdd(c *module.Context, args []string) (*module.Response, error) {
	own := false
	if len(args) > 0 && (strings.EqualFold(args[0], "me") || strings.EqualFold(args[0], "eu")) {
		own = true
		args = args[1:]
	}
	fact := strings.TrimSpace(strings.Join(args, " "))
	if fact == "" {
		return nil, module.Errorf("uso: /ai memory add [me] <fato>")
	}

	if c.Chat.IsGroup {
		if !own && !c.IsAdmin() {
			return nil, module.Errorf("somente administradores podem adicionar fatos do grupo. Use `/ai memory add me <fato>` para um fato seu.")
		}
		scope := aisvc.ScopeChat
		if own {
			scope = aisvc.ScopeParticipant
		}
		inserted, err := c.Services.AI.AddFact(c.Ctx, c.Chat.JID, true, scope, c.Sender.JID, fact)
		if err != nil {
			return nil, err
		}
		if !inserted {
			return &module.Response{Text: "ℹ️ Esse fato já estava na memória."}, nil
		}
		return &module.Response{Text: "🧠 Fato adicionado à memória."}, nil
	}

	inserted, err := c.Services.AI.AddFact(c.Ctx, c.Chat.JID, false, aisvc.ScopeDM, c.Sender.JID, fact)
	if err != nil {
		return nil, err
	}
	if !inserted {
		return &module.Response{Text: "ℹ️ Esse fato já estava na memória."}, nil
	}
	return &module.Response{Text: "🧠 Fato adicionado à sua memória."}, nil
}

func (m *Module) memoryClear(c *module.Context, args []string) (*module.Response, error) {
	target := ""
	if len(args) > 0 {
		target = strings.ToLower(args[0])
	}

	if !c.Chat.IsGroup {
		n, err := c.Services.AI.ClearFacts(c.Ctx, c.Chat.JID, false, aisvc.ScopeDM, c.Sender.JID)
		if err != nil {
			return nil, err
		}
		if err := c.Services.AI.ClearPersonality(c.Ctx, c.Chat.JID, false); err != nil {
			return nil, err
		}
		return &module.Response{Text: fmt.Sprintf("🧹 %d fato(s) e personalidade removido(s) da sua DM.", n)}, nil
	}

	if target == "me" || target == "eu" {
		n, err := c.Services.AI.ClearFacts(c.Ctx, c.Chat.JID, true, aisvc.ScopeParticipant, c.Sender.JID)
		if err != nil {
			return nil, err
		}
		return &module.Response{Text: fmt.Sprintf("🧹 %d fato(s) removido(s) da sua memória neste grupo.", n)}, nil
	}
	if target == "chat" {
		if !c.IsAdmin() {
			return nil, module.Errorf("somente administradores podem limpar a memória do grupo. Use `/ai memory clear me`.")
		}
		n, err := c.Services.AI.ClearFacts(c.Ctx, c.Chat.JID, true, aisvc.ScopeChat, "")
		if err != nil {
			return nil, err
		}
		if err := c.Services.AI.ClearPersonality(c.Ctx, c.Chat.JID, true); err != nil {
			return nil, err
		}
		return &module.Response{Text: fmt.Sprintf("🧹 %d fato(s) e personalidade removido(s) deste grupo.", n)}, nil
	}
	if !c.IsAdmin() {
		return nil, module.Errorf("somente administradores podem limpar a memória do grupo. Use `/ai memory clear me`.")
	}
	if target == "all" || target == "tudo" {
		if !c.Sender.IsBotAdmin {
			return nil, module.Errorf("somente o admin do bot pode limpar toda a memória do grupo.")
		}
		chatCount, err := c.Services.AI.ClearFacts(c.Ctx, c.Chat.JID, true, aisvc.ScopeChat, "")
		if err != nil {
			return nil, err
		}
		ids, err := c.Services.Store.ListParticipantIDs(c.Ctx, c.Chat.JID)
		if err != nil {
			return nil, err
		}
		var participantCount int64
		for _, id := range ids {
			n, err := c.Services.AI.ClearFacts(c.Ctx, c.Chat.JID, true, aisvc.ScopeParticipant, id)
			if err != nil {
				return nil, err
			}
			participantCount += n
		}
		return &module.Response{Text: fmt.Sprintf("🧹 %d fato(s) do grupo e %d de participantes removidos.", chatCount, participantCount)}, nil
	}

	n, err := c.Services.AI.ClearFacts(c.Ctx, c.Chat.JID, true, aisvc.ScopeChat, "")
	if err != nil {
		return nil, err
	}
	if err := c.Services.AI.ClearPersonality(c.Ctx, c.Chat.JID, true); err != nil {
		return nil, err
	}
	return &module.Response{Text: fmt.Sprintf("🧹 %d fato(s) e personalidade removido(s) deste grupo.", n)}, nil
}

func (m *Module) memoryShare(c *module.Context, args []string) (*module.Response, error) {
	if len(args) == 0 {
		return nil, module.Errorf("uso: /ai memory share on|off")
	}
	on := strings.EqualFold(args[0], "on") || strings.EqualFold(args[0], "ligar") || strings.EqualFold(args[0], "true")
	value := "false"
	if on {
		value = "true"
	}

	if c.Chat.IsGroup {
		if !c.IsAdmin() {
			return nil, module.Errorf("somente administradores do grupo podem alterar o uso da memória de DM.")
		}
		if err := c.Services.Settings.Set(c.Ctx, "ai.memory.use_dm", c.Chat.JID, value); err != nil {
			return nil, err
		}
		return &module.Response{Text: "✅ Uso de memória de DM neste grupo: " + yesNo(on)}, nil
	}

	if err := c.Services.Settings.Set(c.Ctx, "ai.memory.share_dm", c.Chat.JID, value); err != nil {
		return nil, err
	}
	return &module.Response{Text: "✅ Compartilhamento da sua memória com grupos: " + yesNo(on)}, nil
}

func (m *Module) personality(c *module.Context, args []string) (*module.Response, error) {
	if c.Chat.IsGroup && !c.IsAdmin() {
		return nil, module.Errorf("somente administradores do grupo podem alterar a personalidade.")
	}
	if len(args) == 0 {
		current, err := c.Services.AI.Personality(c.Ctx, c.Chat.JID, c.Chat.IsGroup)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(current) == "" {
			return &module.Response{Text: "A personalidade está vazia. Use `/ai personality <texto>` para definir."}, nil
		}
		return &module.Response{Text: "*Personalidade atual*\n\n" + current}, nil
	}
	text := strings.Join(args, " ")
	if strings.EqualFold(text, "clear") || strings.EqualFold(text, "limpar") {
		text = ""
	}
	if err := c.Services.AI.SetPersonality(c.Ctx, c.Chat.JID, c.Chat.IsGroup, text); err != nil {
		return nil, err
	}
	if text == "" {
		return &module.Response{Text: "✅ Personalidade removida."}, nil
	}
	return &module.Response{Text: "✅ Personalidade atualizada."}, nil
}

func (m *Module) reset(c *module.Context) (*module.Response, error) {
	if err := requireAdmin(c); err != nil {
		return nil, err
	}
	n, err := c.Services.AI.ResetHistory(c.Ctx, c.Chat.JID)
	if err != nil {
		return nil, err
	}
	return &module.Response{Text: fmt.Sprintf("🧹 Histórico limpo (%d turnos).", n)}, nil
}

func (m *Module) helpText() string {
	return strings.Join([]string{
		"*AI*",
		"",
		"• `/ai <pergunta>` — conversa com a IA",
		"• `/ai status` — modelo, memória e histórico",
		"• `/ai on|off` — liga/desliga a IA neste chat (admin)",
		"• `/ai memory` — mostra o MEMORY.MD",
		"• `/ai memory add <fato>` — memória do grupo/DM (admin no grupo)",
		"• `/ai memory add me <fato>` — sua memória no grupo",
		"• `/ai memory clear [me|chat|all]` — limpa a memória (me=seus fatos, chat=todo o chat, all=tudo)",
		"• `/ai memory share on|off` — DM→grupo (consentimento)",
		"• `/ai personality [texto|clear]` — primeiro bloco da memória",
		"• `/ai reset` — limpa o histórico de conversa (contexto)",
		"• `/ai contexto` — mesmo que `/ai reset` (limpa o contexto da IA)",
	}, "\n")
}

func requireAdmin(c *module.Context) error {
	if c.Sender.IsBotAdmin {
		return nil
	}
	if c.Chat.IsGroup && c.Sender.IsGroupAdmin {
		return nil
	}
	if c.Chat.IsGroup {
		return module.Errorf("somente administradores do grupo podem fazer isso.")
	}
	return module.Errorf("somente o admin do bot pode fazer isso na DM.")
}

func sendLong(c *module.Context, text string) (*module.Response, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, module.Errorf("resposta vazia.")
	}
	if len(text) <= maxMessage {
		msgID, err := c.Bot.Send(c.Ctx, c.Chat.JID, text)
		if err != nil {
			return nil, err
		}
		_ = c.Services.Store.AppendAIMessage(c.Ctx, store.AIMessage{
			ChatJID:     c.Chat.JID,
			SenderJID:   c.Sender.JID,
			SenderName:  c.Sender.Name,
			WAMessageID: msgID,
			Role:        "assistant",
			Content:     text,
		})
		return &module.Response{Text: text, Quote: true}, nil
	}
	chunks := splitText(text, maxMessage)
	for _, chunk := range chunks[:len(chunks)-1] {
		msgID, err := c.Bot.Send(c.Ctx, c.Chat.JID, chunk)
		if err != nil {
			return nil, err
		}
		_ = c.Services.Store.AppendAIMessage(c.Ctx, store.AIMessage{
			ChatJID:     c.Chat.JID,
			SenderJID:   c.Sender.JID,
			SenderName:  c.Sender.Name,
			WAMessageID: msgID,
			Role:        "assistant",
			Content:     chunk,
		})
	}
	msgID, err := c.Bot.Send(c.Ctx, c.Chat.JID, chunks[len(chunks)-1])
	if err != nil {
		return nil, err
	}
	_ = c.Services.Store.AppendAIMessage(c.Ctx, store.AIMessage{
		ChatJID:     c.Chat.JID,
		SenderJID:   c.Sender.JID,
		SenderName:  c.Sender.Name,
		WAMessageID: msgID,
		Role:        "assistant",
		Content:     chunks[len(chunks)-1],
	})
	return &module.Response{Text: chunks[len(chunks)-1], Quote: true}, nil
}

func splitText(text string, max int) []string {
	var chunks []string
	for len(text) > max {
		cut := strings.LastIndex(text[:max], "\n")
		if cut < max/2 {
			cut = max
		}
		chunks = append(chunks, strings.TrimSpace(text[:cut]))
		text = strings.TrimSpace(text[cut:])
	}
	if text != "" {
		chunks = append(chunks, text)
	}
	return chunks
}

func yesNo(v bool) string {
	if v {
		return "sim"
	}
	return "não"
}
