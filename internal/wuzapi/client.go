// Package wuzapi is a minimal client for the WuzAPI HTTP API. The bot only
// sends messages and reads group/session metadata; QR and session lifecycle
// stay in WuzAPI.
package wuzapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// APIError is a structured error returned by WuzAPI.
type APIError struct {
	Status  int
	Code    int
	Message string
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.Status)
	}
	if e.Status > 0 {
		return fmt.Sprintf("wuzapi: %s (http %d)", msg, e.Status)
	}
	return "wuzapi: " + msg
}

// Client talks to a single WuzAPI instance.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New builds a client. The HTTP client must have a timeout.
func New(baseURL, token string, timeout time.Duration) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: timeout},
	}
}

type envelope struct {
	Code    int             `json:"code"`
	Data    json.RawMessage `json:"data"`
	Success bool            `json:"success"`
	Error   string          `json:"error"`
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("wuzapi: encode request: %w", err)
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("wuzapi: build request: %w", err)
	}
	req.Header.Set("Token", c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("wuzapi: request %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("wuzapi: read response: %w", err)
	}

	var env envelope
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &env)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &APIError{Status: resp.StatusCode, Code: env.Code, Message: firstNonEmpty(env.Error, strings.TrimSpace(string(raw)))}
	}
	if len(raw) > 0 && !env.Success && env.Error != "" {
		return &APIError{Status: resp.StatusCode, Code: env.Code, Message: env.Error}
	}
	if out != nil {
		if len(env.Data) == 0 || string(env.Data) == "null" {
			return nil
		}
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("wuzapi: decode data: %w", err)
		}
	}
	return nil
}

// SendText sends a plain text message to a full JID. reply may be nil.
func (c *Client) SendText(ctx context.Context, to, text string, reply *ContextInfo) (*SendResult, error) {
	if strings.TrimSpace(to) == "" {
		return nil, errors.New("wuzapi: empty destination")
	}
	req := SendTextRequest{Phone: to, Body: text, ContextInfo: reply}
	var out SendResult
	if err := c.do(ctx, http.MethodPost, "/chat/send/text", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GroupInfo returns the participants of a group.
func (c *Client) GroupInfo(ctx context.Context, groupJID string) (*GroupInfo, error) {
	var out GroupInfo
	if err := c.do(ctx, http.MethodGet, "/group/info", map[string]string{"GroupJID": groupJID}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SessionStatus returns the current connection state.
func (c *Client) SessionStatus(ctx context.Context) (*SessionStatus, error) {
	var out SessionStatus
	if err := c.do(ctx, http.MethodGet, "/session/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetWebhook configures the URL and event subscriptions in WuzAPI. It is
// optional; most deployments configure the webhook in the WuzAPI admin UI.
func (c *Client) SetWebhook(ctx context.Context, url string, events []string) error {
	body := map[string]any{"webhookURL": url}
	if len(events) > 0 {
		body["subscribe"] = events
	}
	return c.do(ctx, http.MethodPost, "/webhook", body, nil)
}

// MarkRead marks messages as read.
func (c *Client) MarkRead(ctx context.Context, chatJID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return c.do(ctx, http.MethodPost, "/chat/markread", map[string]any{
		"Id":        ids,
		"ChatPhone": chatJID,
	}, nil)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
