package web

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/perms"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/wuzapi"
)

type pageData struct {
	Title         string
	Nav           string
	Version       string
	Uptime        string
	CSRF          string
	Flash         string
	Error         string
	LoginNonce    string
	Stats         store.Stats
	Modules       []moduleView
	AIConfigured  bool
	AIModel       string
	SoulSource    string
	Session       *wuzapi.SessionStatus
	SessionErr    string
	Audit         []store.AuditEntry
	Settings      []settings.Effective
	Chat          *store.Chat
	IsGroup       bool
	Policy        perms.PolicyView
	DM            perms.PolicyView
	Personality   string
	Facts         []store.Fact
	Participants  []participantFacts
	History       []store.AIMessage
	Chats         []chatRow
	GroupPolicies []policyRow
	GroupDefault  string

	// Roles page
	Roles         []roleView
	ModuleActions []string

	// Single role page
	Role    store.Role
	Members []string
	Rules   map[string]bool // action -> allowed
}

type roleView struct {
	Role    store.Role
	Members []string
	Rules   map[string]bool // action -> allowed
}

type moduleView struct {
	ID          string
	Name        string
	Command     string
	Description string
	Enabled     bool
}

type participantFacts struct {
	JID   string
	Facts []store.Fact
}

type chatRow struct {
	Chat   store.Chat
	Policy string
}

type policyRow struct {
	JID    string
	Title  string
	Policy perms.PolicyView
}

func (s *Server) baseData(r *http.Request, title, nav string) pageData {
	return pageData{
		Title:   title,
		Nav:     nav,
		Version: s.version,
		Uptime:  humanDuration(time.Since(s.startedAt)),
		CSRF:    s.csrfFor(r),
		Flash:   r.URL.Query().Get("msg"),
		Error:   r.URL.Query().Get("err"),
	}
}

func fmtTime(v string) string {
	t := store.Time(v)
	if t.IsZero() {
		if v == "" {
			return "—"
		}
		return v
	}
	return t.Local().Format("02/01/2006 15:04")
}

func sourceLabel(s settings.Source) string {
	switch s {
	case settings.SourceChat:
		return "chat"
	case settings.SourceGlobal:
		return "global"
	default:
		return "padrão"
	}
}

func yesNo(v bool) string {
	if v {
		return "sim"
	}
	return "não"
}

func truncate(v string, max int) string {
	if len(v) <= max {
		return v
	}
	return v[:max] + "…"
}

func humanDuration(d time.Duration) string {
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	minutes := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, minutes)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return strconv.Itoa(minutes) + "m"
}
