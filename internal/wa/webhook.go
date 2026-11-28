package wa

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrNotMessage is returned for webhook types other than Message.
var ErrNotMessage = errors.New("wa: not a message event")

// ParseEnvelope accepts both WuzAPI webhook formats: application/json and the
// legacy form body with jsonData.
func ParseEnvelope(body []byte, contentType string) (*Envelope, error) {
	body = []byte(strings.TrimSpace(string(body)))
	if len(body) == 0 {
		return nil, errors.New("wa: empty webhook body")
	}

	var raw []byte
	var form url.Values
	if strings.Contains(strings.ToLower(contentType), "application/x-www-form-urlencoded") {
		values, err := url.ParseQuery(string(body))
		if err != nil {
			return nil, fmt.Errorf("wa: parse form body: %w", err)
		}
		form = values
		raw = []byte(values.Get("jsonData"))
		if len(raw) == 0 {
			return nil, errors.New("wa: form body without jsonData")
		}
	} else {
		raw = body
	}

	var env Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("wa: decode envelope: %w", err)
	}
	if form != nil {
		// In form mode these identifiers travel as sibling fields, not inside
		// jsonData.
		if env.UserID == "" {
			env.UserID = form.Get("userID")
		}
		if env.InstanceName == "" {
			env.InstanceName = form.Get("instanceName")
		}
	}
	if env.Type == "" && len(env.Event) == 0 {
		return nil, errors.New("wa: envelope without type or event")
	}
	return &env, nil
}

// ParseMessage converts a Message envelope into an Event.
func ParseMessage(env *Envelope) (*Event, error) {
	if env == nil {
		return nil, errors.New("wa: nil envelope")
	}
	if env.Type != "Message" {
		return nil, ErrNotMessage
	}
	if len(env.Event) == 0 || string(env.Event) == "null" {
		return nil, errors.New("wa: message envelope without event")
	}
	var ev Event
	if err := json.Unmarshal(env.Event, &ev); err != nil {
		return nil, fmt.Errorf("wa: decode message event: %w", err)
	}
	if ev.Info.ID == "" {
		return nil, errors.New("wa: message without ID")
	}
	if ev.Info.Chat == "" {
		return nil, errors.New("wa: message without chat")
	}
	return &ev, nil
}

// ParseBody is a convenience that handles both steps.
func ParseBody(body []byte, contentType string) (*Envelope, *Event, error) {
	env, err := ParseEnvelope(body, contentType)
	if err != nil {
		return nil, nil, err
	}
	ev, err := ParseMessage(env)
	if err != nil {
		return env, nil, err
	}
	return env, ev, nil
}

// Command splits a prefixed command. It returns ok=false when the text does
// not start with the prefix.
func Command(text, prefix string) (cmd string, args []string, ok bool) {
	text = strings.TrimSpace(text)
	if prefix == "" {
		prefix = "/"
	}
	if !strings.HasPrefix(text, prefix) {
		return "", nil, false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(text, prefix))
	if rest == "" {
		return "", nil, false
	}
	fields := strings.Fields(rest)
	cmd = strings.ToLower(fields[0])
	return cmd, fields[1:], true
}
