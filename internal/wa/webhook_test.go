package wa

import (
	"encoding/json"
	"net/url"
	"testing"
)

const sampleMessage = `{
  "type": "Message",
  "event": {
    "Info": {
      "Chat": "120363000000000000@g.us",
      "Sender": "5511999999999@s.whatsapp.net",
      "SenderAlt": "123456789@lid",
      "IsGroup": true,
      "ID": "3EB0ABCD",
      "PushName": "Ana",
      "Timestamp": "2026-01-02T15:04:05Z"
    },
    "Message": {
      "extendedTextMessage": {
        "text": "/config -p allow @5511888888888",
        "contextInfo": {
          "stanzaId": "QUOTED",
          "mentionedJID": ["5511888888888@s.whatsapp.net"]
        }
      }
    }
  }
}`

func TestParseEnvelopeJSON(t *testing.T) {
	env, ev, err := ParseBody([]byte(sampleMessage), "application/json")
	if err != nil {
		t.Fatal(err)
	}
	if env.Type != "Message" {
		t.Fatalf("type = %q", env.Type)
	}
	if ev.Info.Chat != "120363000000000000@g.us" {
		t.Fatalf("chat = %q", ev.Info.Chat)
	}
	if got := ev.Message.Text(); got != "/config -p allow @5511888888888" {
		t.Fatalf("text = %q", got)
	}
	if mentions := ev.Message.Mentions(); len(mentions) != 1 || mentions[0] != "5511888888888@s.whatsapp.net" {
		t.Fatalf("mentions = %+v", mentions)
	}
	if ev.Message.QuoteID() != "QUOTED" {
		t.Fatalf("quote = %q", ev.Message.QuoteID())
	}
}

func TestParseEnvelopeForm(t *testing.T) {
	form := url.Values{"jsonData": {sampleMessage}, "userID": {"1"}, "instanceName": {"bot"}}
	body := []byte(form.Encode())
	env, ev, err := ParseBody(body, "application/x-www-form-urlencoded")
	if err != nil {
		t.Fatal(err)
	}
	if env.InstanceName != "bot" {
		t.Fatalf("instance = %q", env.InstanceName)
	}
	if ev.Info.ID != "3EB0ABCD" {
		t.Fatalf("id = %q", ev.Info.ID)
	}
}

func TestParseEnvelopeRejectsEmpty(t *testing.T) {
	if _, err := ParseEnvelope(nil, "application/json"); err == nil {
		t.Fatal("expected error")
	}
	if _, err := ParseEnvelope([]byte("{}"), "application/json"); err == nil {
		t.Fatal("expected error for empty envelope")
	}
}

func TestParseMessageIgnoresOtherTypes(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{"type": "ReadReceipt", "event": map[string]any{}})
	env, err := ParseEnvelope(raw, "application/json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseMessage(env); err != ErrNotMessage {
		t.Fatalf("expected ErrNotMessage, got %v", err)
	}
}

func TestTextExtraction(t *testing.T) {
	tests := []struct {
		name string
		msg  Message
		want string
	}{
		{"conversation", Message{Conversation: "hi"}, "hi"},
		{"caption", Message{ImageMessage: &Media{Caption: "photo"}}, "photo"},
		{"document caption", Message{DocumentMessage: &Document{Caption: "doc"}}, "doc"},
		{"button", Message{ButtonsResponseMessage: &ButtonsResponse{SelectedDisplayText: "Yes"}}, "Yes"},
		{"list", Message{ListResponseMessage: &ListResponse{Title: "Option"}}, "Option"},
		{"protocol", Message{ProtocolMessage: &Protocol{Type: "REVOKE"}, Conversation: "x"}, "x"},
	}
	for _, tc := range tests {
		if got := tc.msg.Text(); got != tc.want {
			t.Fatalf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestCommand(t *testing.T) {
	cmd, args, ok := Command("  /AI status  ", "/")
	if !ok || cmd != "ai" || len(args) != 1 || args[0] != "status" {
		t.Fatalf("unexpected parse: %q %+v %v", cmd, args, ok)
	}
	if _, _, ok := Command("hello", "/"); ok {
		t.Fatal("plain text must not parse as command")
	}
	if _, _, ok := Command("/", "/"); ok {
		t.Fatal("empty command must not parse")
	}
}

func TestActionable(t *testing.T) {
	if !(Message{Conversation: "x"}).IsActionable() {
		t.Fatal("expected actionable")
	}
	if (Message{ProtocolMessage: &Protocol{Type: "REVOKE"}, Conversation: "x"}).IsActionable() {
		t.Fatal("protocol message must not be actionable")
	}
	if (Message{ReactionMessage: &Reaction{Text: "👍"}}).IsActionable() {
		t.Fatal("reaction must not be actionable")
	}
}

func TestProtocolTypeUnmarshal(t *testing.T) {
	var p Protocol
	if err := json.Unmarshal([]byte(`{"type":"REVOKE"}`), &p); err != nil {
		t.Fatalf("string type: %v", err)
	}
	if p.Type != "REVOKE" {
		t.Fatalf("got %q want REVOKE", p.Type)
	}
	if err := json.Unmarshal([]byte(`{"type":5}`), &p); err != nil {
		t.Fatalf("number type: %v", err)
	}
	if p.Type != "5" {
		t.Fatalf("got %q want 5", p.Type)
	}
}
