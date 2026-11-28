package wuzapi

import (
	"bytes"
	"fmt"
	"strconv"
	"time"
)

// JSONTime is a time.Time that accepts JSON numbers (unix seconds) or RFC3339
// strings. WuzAPI sometimes sends timestamps as numbers instead of strings.
type JSONTime time.Time

// UnmarshalJSON accepts a JSON number (unix seconds) or a JSON string.
func (t *JSONTime) UnmarshalJSON(data []byte) error {
	if string(data) == "null" || len(bytes.Trim(data, `" `)) == 0 {
		return nil
	}
	data = bytes.Trim(data, `" `)
	if n, err := strconv.ParseFloat(string(data), 64); err == nil {
		*t = JSONTime(time.Unix(int64(n), 0))
		return nil
	}
	tt, err := time.Parse(time.RFC3339, string(data))
	if err != nil {
		return fmt.Errorf("wuzapi: cannot parse timestamp %q: %w", string(data), err)
	}
	*t = JSONTime(tt)
	return nil
}

// ContextInfo quotes a message and/or mentions users.
type ContextInfo struct {
	StanzaID     string   `json:"StanzaId,omitempty"`
	Participant  string   `json:"Participant,omitempty"`
	MentionedJID []string `json:"MentionedJID,omitempty"`
}

// SendTextRequest is the payload of POST /chat/send/text.
type SendTextRequest struct {
	Phone       string       `json:"Phone"`
	Body        string       `json:"Body"`
	ID          string       `json:"Id,omitempty"`
	ContextInfo *ContextInfo `json:"ContextInfo,omitempty"`
	LinkPreview bool         `json:"LinkPreview,omitempty"`
}

// SendResult is the response of a send operation.
type SendResult struct {
	Details   string   `json:"Details"`
	ID        string   `json:"Id"`
	Timestamp JSONTime `json:"Timestamp"`
}

// GroupInfo is the response of GET /group/info.
type GroupInfo struct {
	JID          string        `json:"JID"`
	Name         string        `json:"Name"`
	OwnerJID     string        `json:"OwnerJID"`
	Participants []Participant `json:"Participants"`
}

// Participant is one group member.
type Participant struct {
	JID          string `json:"JID"`
	IsAdmin      bool   `json:"IsAdmin"`
	IsSuperAdmin bool   `json:"IsSuperAdmin"`
}

// SessionStatus is the response of GET /session/status.
type SessionStatus struct {
	Connected bool   `json:"connected"`
	LoggedIn  bool   `json:"loggedIn"`
	JID       string `json:"jid"`
	Name      string `json:"name"`
}
