package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/ai"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/config"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/perms"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/wuzapi"
)

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static/*
var staticFS embed.FS

const (
	sessionCookie = "wbp_session"
	loginCookie   = "wbp_login"
	sessionCtxKey = contextKey("session_exp")
)

type contextKey string

// Options are the panel dependencies.
type Options struct {
	Config    *config.Config
	Logger    *slog.Logger
	Store     *store.Store
	Settings  *settings.Service
	Perms     *perms.Service
	AI        *ai.Service
	Client    *wuzapi.Client
	Registry  *module.Registry
	Version   string
	StartedAt time.Time
}

// Server serves the administration panel.
type Server struct {
	cfg       config.WebConfig
	log       *slog.Logger
	store     *store.Store
	settings  *settings.Service
	perms     *perms.Service
	ai        *ai.Service
	client    *wuzapi.Client
	registry  *module.Registry
	version   string
	startedAt time.Time
	secret    []byte
	tpl       *template.Template
	handler   http.Handler
	login     *loginLimiter
}

// New builds the panel.
func New(opts Options) (*Server, error) {
	secret := sha256.Sum256([]byte("wuzapi-bot-template/panel/" + opts.Config.Web.Password))
	s := &Server{
		cfg:       opts.Config.Web,
		log:       opts.Logger,
		store:     opts.Store,
		settings:  opts.Settings,
		perms:     opts.Perms,
		ai:        opts.AI,
		client:    opts.Client,
		registry:  opts.Registry,
		version:   opts.Version,
		startedAt: opts.StartedAt,
		secret:    secret[:],
		login:     newLoginLimiter(5, 5*time.Minute),
	}

	funcs := template.FuncMap{
		"pathEscape":    url.PathEscape,
		"fmtTime":       fmtTime,
		"sourceLabel":   sourceLabel,
		"joinLines":     func(v []string) string { return strings.Join(v, "\n") },
		"policySummary": func(p perms.Policy) string { return p.Summary() },
		"yesNo":         yesNo,
		"truncate":      truncate,
		"add":           func(a, b int) int { return a + b },
	}
	tpl, err := template.New("panel").Funcs(funcs).ParseFS(templatesFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("web: parse templates: %w", err)
	}
	s.tpl = tpl
	s.handler = s.routes()
	return s, nil
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginSubmit)
	mux.Handle("POST /logout", s.auth(http.HandlerFunc(s.logout)))

	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))

	mux.Handle("GET /{$}", s.auth(http.HandlerFunc(s.dashboard)))
	mux.Handle("GET /settings", s.auth(http.HandlerFunc(s.settingsPage)))
	mux.Handle("POST /settings", s.auth(http.HandlerFunc(s.settingsSave)))
	mux.Handle("POST /settings/reset", s.auth(http.HandlerFunc(s.settingsReset)))
	mux.Handle("GET /chats", s.auth(http.HandlerFunc(s.chatsPage)))
	mux.Handle("GET /chats/{jid}", s.auth(http.HandlerFunc(s.chatPage)))
	mux.Handle("POST /chats/{jid}/settings", s.auth(http.HandlerFunc(s.chatSettingsSave)))
	mux.Handle("POST /chats/{jid}/settings/reset", s.auth(http.HandlerFunc(s.chatSettingsReset)))
	mux.Handle("POST /chats/{jid}/policy", s.auth(http.HandlerFunc(s.chatPolicySave)))
	mux.Handle("POST /chats/{jid}/personality", s.auth(http.HandlerFunc(s.chatPersonalitySave)))
	mux.Handle("POST /chats/{jid}/facts", s.auth(http.HandlerFunc(s.chatFactAdd)))
	mux.Handle("POST /chats/{jid}/facts/{id}/delete", s.auth(http.HandlerFunc(s.chatFactDelete)))
	mux.Handle("GET /policies", s.auth(http.HandlerFunc(s.policiesPage)))
	mux.Handle("POST /policies/dm", s.auth(http.HandlerFunc(s.dmPolicySave)))
	mux.Handle("GET /roles", s.auth(http.HandlerFunc(s.rolesPage)))
	mux.Handle("GET /roles/{id}", s.auth(http.HandlerFunc(s.rolePage)))
	mux.Handle("POST /roles", s.auth(http.HandlerFunc(s.rolesSave)))
	mux.Handle("POST /roles/{id}/members", s.auth(http.HandlerFunc(s.roleMemberAdd)))
	mux.Handle("POST /roles/{id}/members/{jid}/delete", s.auth(http.HandlerFunc(s.roleMemberDelete)))
	mux.Handle("POST /roles/{id}/rules", s.auth(http.HandlerFunc(s.roleRuleSave)))
	mux.Handle("GET /audit", s.auth(http.HandlerFunc(s.auditPage)))

	return s.wrap(mux)
}

func (s *Server) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; style-src 'self'; img-src 'self' data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")

		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panel panic", "error", rec, "path", r.URL.Path)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
			s.log.Debug("panel request", "method", r.Method, "path", r.URL.Path, "duration_ms", time.Since(start).Milliseconds())
		}()

		if strings.HasPrefix(r.URL.Path, "/static/") {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		} else {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exp, ok := s.session(r)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		ctx := context.WithValue(r.Context(), sessionCtxKey, exp)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) session(r *http.Request) (int64, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return 0, false
	}
	parts := strings.SplitN(cookie.Value, ".", 2)
	if len(parts) != 2 {
		return 0, false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().Unix() >= exp {
		return 0, false
	}
	expected := s.sign("session:" + parts[0])
	if !hmac.Equal([]byte(expected), []byte(parts[1])) {
		return 0, false
	}
	return exp, true
}

func (s *Server) setSession(w http.ResponseWriter, exp int64) {
	value := strconv.FormatInt(exp, 10) + "." + s.sign("session:"+strconv.FormatInt(exp, 10))
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(s.cfg.SessionTTL.Seconds()),
	})
}

func (s *Server) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", HttpOnly: true,
		Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: -1,
	})
}

func (s *Server) csrfFor(r *http.Request) string {
	exp, _ := r.Context().Value(sessionCtxKey).(int64)
	return s.sign("csrf:" + strconv.FormatInt(exp, 10))
}

func (s *Server) checkCSRF(r *http.Request) bool {
	exp, ok := r.Context().Value(sessionCtxKey).(int64)
	if !ok {
		return false
	}
	got := r.FormValue("csrf")
	want := s.sign("csrf:" + strconv.FormatInt(exp, 10))
	return hmac.Equal([]byte(got), []byte(want))
}

func (s *Server) sign(message string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "degraded", "error": "database"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"version":        s.version,
		"uptime_seconds": int(time.Since(s.startedAt).Seconds()),
	})
}

func (s *Server) render(w http.ResponseWriter, name string, data pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tpl.ExecuteTemplate(w, name, data); err != nil {
		s.log.Error("render failed", "template", name, "error", err)
	}
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.session(r); ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.renderLogin(w, "")
}

// renderLogin issues a fresh nonce and CSRF token so a failed attempt can be
// retried without reloading the page.
func (s *Server) renderLogin(w http.ResponseWriter, message string) {
	nonce := randomHex(16)
	http.SetCookie(w, &http.Cookie{
		Name: loginCookie, Value: nonce, Path: "/login", HttpOnly: true,
		Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: 300,
	})
	s.render(w, "login.html", pageData{
		Title:      "Entrar",
		LoginNonce: nonce,
		CSRF:       s.sign("login:" + nonce),
		Error:      message,
	})
}

func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.login.Allow(ip) {
		s.renderLogin(w, "Muitas tentativas. Aguarde alguns minutos.")
		return
	}
	nonceCookie, err := r.Cookie(loginCookie)
	if err != nil || nonceCookie.Value == "" || nonceCookie.Value != r.FormValue("nonce") {
		s.renderLogin(w, "Sessão de login expirada. Tente novamente.")
		return
	}
	expected := s.sign("login:" + nonceCookie.Value)
	if !hmac.Equal([]byte(expected), []byte(r.FormValue("csrf"))) {
		s.renderLogin(w, "Requisição inválida.")
		return
	}

	password := r.FormValue("password")
	if subtle.ConstantTimeCompare([]byte(password), []byte(s.cfg.Password)) != 1 {
		s.login.Fail(ip)
		s.log.Warn("panel login failed", "ip", ip)
		s.renderLogin(w, "Senha incorreta.")
		return
	}

	s.login.Reset(ip)
	http.SetCookie(w, &http.Cookie{Name: loginCookie, Value: "", Path: "/login", MaxAge: -1})
	exp := time.Now().Add(s.cfg.SessionTTL).Unix()
	s.setSession(w, exp)
	s.log.Info("panel login", "ip", ip)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}
	s.clearSession(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	return host
}

type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string]*loginAttempt
	max      int
	window   time.Duration
}

type loginAttempt struct {
	count int
	until time.Time
}

func newLoginLimiter(max int, window time.Duration) *loginLimiter {
	return &loginLimiter{attempts: make(map[string]*loginAttempt), max: max, window: window}
}

func (l *loginLimiter) Allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.attempts[ip]
	if !ok || time.Now().After(a.until) {
		return true
	}
	return a.count < l.max
}

func (l *loginLimiter) Fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.attempts[ip]
	if !ok || time.Now().After(a.until) {
		l.attempts[ip] = &loginAttempt{count: 1, until: time.Now().Add(l.window)}
		return
	}
	a.count++
}

func (l *loginLimiter) Reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, ip)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
