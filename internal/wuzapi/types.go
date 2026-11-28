package wuzapi

import "time"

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
	Details   string    `json:"Details"`
	ID        string    `json:"Id"`
	Timestamp time.Time `json:"Timestamp"`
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
