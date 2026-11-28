// Package wa parses WuzAPI webhook payloads into a small, stable event model.
package wa

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Envelope is the top-level webhook body in JSON mode. In form mode the same
// object arrives inside the jsonData field.
type Envelope struct {
	Type         string          `json:"type"`
	Event        json.RawMessage `json:"event"`
	UserID       string          `json:"userID"`
	InstanceName string          `json:"instanceName"`
	Token        string          `json:"token"`
}

// Event is the subset of a whatsmeow Message event used by the bot.
type Event struct {
	Info    Info    `json:"Info"`
	Message Message `json:"Message"`
}

// Info mirrors whatsmeow's types.MessageInfo JSON encoding (Go field names).
type Info struct {
	Chat         string    `json:"Chat"`
	Sender       string    `json:"Sender"`
	SenderAlt    string    `json:"SenderAlt"`
	RecipientAlt string    `json:"RecipientAlt"`
	IsFromMe     bool      `json:"IsFromMe"`
	IsGroup      bool      `json:"IsGroup"`
	ID           string    `json:"ID"`
	ServerID     int       `json:"ServerID"`
	Type         string    `json:"Type"`
	Category     string    `json:"Category"`
	PushName     string    `json:"PushName"`
	Timestamp    time.Time `json:"Timestamp"`
}

// Message mirrors the protobuf JSON of waE2E.Message (lowercase keys).
type Message struct {
	Conversation               string               `json:"conversation"`
	ExtendedTextMessage        *ExtendedText        `json:"extendedTextMessage"`
	ImageMessage               *Media               `json:"imageMessage"`
	VideoMessage               *Media               `json:"videoMessage"`
	AudioMessage               *Media               `json:"audioMessage"`
	DocumentMessage            *Document            `json:"documentMessage"`
	StickerMessage             *Media               `json:"stickerMessage"`
	ButtonsResponseMessage     *ButtonsResponse     `json:"buttonsResponseMessage"`
	ListResponseMessage        *ListResponse        `json:"listResponseMessage"`
	TemplateButtonReplyMessage *TemplateButtonReply `json:"templateButtonReplyMessage"`
	ReactionMessage            *Reaction            `json:"reactionMessage"`
	ProtocolMessage            *Protocol            `json:"protocolMessage"`
	EditedMessage              *Message             `json:"editedMessage"`
}

// ExtendedText is an extended text message.
type ExtendedText struct {
	Text        string       `json:"text"`
	ContextInfo *ContextInfo `json:"contextInfo"`
}

// Media covers image, video, audio and sticker captions.
type Media struct {
	Caption     string       `json:"caption"`
	Mimetype    string       `json:"mimetype"`
	ContextInfo *ContextInfo `json:"contextInfo"`
}

// Document covers document captions and filenames.
type Document struct {
	Caption     string       `json:"caption"`
	FileName    string       `json:"fileName"`
	Mimetype    string       `json:"mimetype"`
	ContextInfo *ContextInfo `json:"contextInfo"`
}

// ButtonsResponse is a legacy button reply.
type ButtonsResponse struct {
	SelectedButtonID    string `json:"selectedButtonID"`
	SelectedDisplayText string `json:"selectedDisplayText"`
}

// ListResponse is a list selection.
type ListResponse struct {
	Title             string `json:"title"`
	SingleSelectReply struct {
		SelectedRowID string `json:"selectedRowId"`
	} `json:"singleSelectReply"`
}

// TemplateButtonReply is a template button reply.
type TemplateButtonReply struct {
	SelectedID          string `json:"selectedID"`
	SelectedDisplayText string `json:"selectedDisplayText"`
}

// Reaction is an emoji reaction.
type Reaction struct {
	Text              string `json:"text"`
	Key               Key    `json:"key"`
	SenderTimestampMS int64  `json:"senderTimestampMS"`
}

// ProtocolType carries a protocol message type. WuzAPI may send it as a
// string or as a number depending on the event, so we accept both.
type ProtocolType string

// UnmarshalJSON accepts a JSON string or a JSON number. Null is ignored.
func (t *ProtocolType) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*t = ProtocolType(s)
		return nil
	}
	var n float64
	if err := json.Unmarshal(data, &n); err == nil {
		*t = ProtocolType(fmt.Sprintf("%.0f", n))
		return nil
	}
	return fmt.Errorf("wa: cannot unmarshal protocol type: %s", data)
}

// Protocol carries revokes and other protocol messages.
type Protocol struct {
	Type ProtocolType `json:"type"`
}

// Key identifies a message.
type Key struct {
	RemoteJID string `json:"remoteJID"`
	FromMe    bool   `json:"fromMe"`
	ID        string `json:"ID"`
}

// ContextInfo carries mentions and quote references.
type ContextInfo struct {
	StanzaID     string   `json:"stanzaId"`
	Participant  string   `json:"participant"`
	MentionedJID []string `json:"mentionedJID"`
}

// IsGroupChat reports whether the JID is a group.
func IsGroupChat(jid string) bool { return strings.HasSuffix(jid, "@g.us") }

// Text returns the best textual representation of the message.
func (m Message) Text() string {
	switch {
	case m.Conversation != "":
		return m.Conversation
	case m.ExtendedTextMessage != nil && m.ExtendedTextMessage.Text != "":
		return m.ExtendedTextMessage.Text
	case m.ImageMessage != nil && m.ImageMessage.Caption != "":
		return m.ImageMessage.Caption
	case m.VideoMessage != nil && m.VideoMessage.Caption != "":
		return m.VideoMessage.Caption
	case m.DocumentMessage != nil && m.DocumentMessage.Caption != "":
		return m.DocumentMessage.Caption
	case m.ButtonsResponseMessage != nil:
		if m.ButtonsResponseMessage.SelectedDisplayText != "" {
			return m.ButtonsResponseMessage.SelectedDisplayText
		}
		return m.ButtonsResponseMessage.SelectedButtonID
	case m.ListResponseMessage != nil:
		if m.ListResponseMessage.Title != "" {
			return m.ListResponseMessage.Title
		}
		return m.ListResponseMessage.SingleSelectReply.SelectedRowID
	case m.TemplateButtonReplyMessage != nil:
		if m.TemplateButtonReplyMessage.SelectedDisplayText != "" {
			return m.TemplateButtonReplyMessage.SelectedDisplayText
		}
		return m.TemplateButtonReplyMessage.SelectedID
	default:
		return ""
	}
}

// Context returns the context info of the first message part that has one.
func (m Message) Context() *ContextInfo {
	switch {
	case m.ExtendedTextMessage != nil && m.ExtendedTextMessage.ContextInfo != nil:
		return m.ExtendedTextMessage.ContextInfo
	case m.ImageMessage != nil && m.ImageMessage.ContextInfo != nil:
		return m.ImageMessage.ContextInfo
	case m.VideoMessage != nil && m.VideoMessage.ContextInfo != nil:
		return m.VideoMessage.ContextInfo
	case m.AudioMessage != nil && m.AudioMessage.ContextInfo != nil:
		return m.AudioMessage.ContextInfo
	case m.DocumentMessage != nil && m.DocumentMessage.ContextInfo != nil:
		return m.DocumentMessage.ContextInfo
	case m.StickerMessage != nil && m.StickerMessage.ContextInfo != nil:
		return m.StickerMessage.ContextInfo
	default:
		return nil
	}
}

// Mentions returns mentioned JIDs.
func (m Message) Mentions() []string {
	if ctx := m.Context(); ctx != nil {
		return ctx.MentionedJID
	}
	return nil
}

// QuoteID returns the quoted message ID, when present.
func (m Message) QuoteID() string {
	if ctx := m.Context(); ctx != nil {
		return ctx.StanzaID
	}
	return ""
}

// IsActionable reports whether the message carries user text.
func (m Message) IsActionable() bool {
	if m.ProtocolMessage != nil || m.ReactionMessage != nil {
		return false
	}
	return strings.TrimSpace(m.Text()) != ""
}
