// Package web serves the dashboard and its API.
package web

import (
	"crypto/rand"
	"crypto/tls"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/guyka2212/server-dashboard/internal/browser"
	"github.com/guyka2212/server-dashboard/internal/config"
	"github.com/guyka2212/server-dashboard/internal/installs"
	"github.com/guyka2212/server-dashboard/internal/model"
	"github.com/guyka2212/server-dashboard/internal/monitor"
	"github.com/guyka2212/server-dashboard/internal/shortcuts"
	"github.com/guyka2212/server-dashboard/internal/store"
)

//go:embed static
var static embed.FS

const (
	cookie = "serverdash_session"
)

type session struct {
	expires time.Time
	account store.Account // at login: changing it ends all sessions
}

type failures struct {
	count int
	since time.Time
}

// Server handles all requests.
type Server struct {
	mon   *monitor.Monitor
	store *store.Store
	conf  config.Config

	mu       sync.Mutex
	sessions map[string]session
	failed   map[string]failures
	login    chan struct{} // password hashing is expensive: one at a time

	terminals chan struct{}

	inst     *installs.Manager  // nil if switched off
	short    *shortcuts.Manager // the same
	own      *installs.Folder   // the user's own apps and tools; the same
	tools    toolWindows
	commands chan struct{}
	tls      *tls.Config     // for the windows
	noWindow map[string]bool // could not be opened
	tickets  map[string]pass
	passes   map[string]pass
	windowMu sync.Mutex
	windows  map[string]*window
	Version  string           // shown on the page, which reloads itself when it changes
	browser  *browser.Browser // nil if switched off

	http.Handler
}

// New returns the handler of the whole site. inst, short and own may be nil.
func New(m *monitor.Monitor, st *store.Store, conf config.Config, inst *installs.Manager, short *shortcuts.Manager, own *installs.Folder) *Server {
	s := &Server{mon: m, store: st, conf: conf, sessions: map[string]session{}, failed: map[string]failures{},
		login: make(chan struct{}, 1), terminals: make(chan struct{}, maxTerminals),
		inst: inst, short: short, own: own, commands: make(chan struct{}, maxCommands), noWindow: map[string]bool{}, tickets: map[string]pass{}, passes: map[string]pass{}, windows: map[string]*window{}}
	mux := http.NewServeMux()
	files, _ := fs.Sub(static, "static")
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.auth(s.handleLogout))
	mux.HandleFunc("GET /api/state", s.auth(s.handleState))
	mux.HandleFunc("POST /api/socket", s.auth(s.handleSocket))
	if conf.Terminal {
		mux.HandleFunc("GET /api/terminal", s.auth(s.handleTerminal))
	}
	mux.HandleFunc("PUT /api/apps/limit", s.auth(s.handleLimit))
	mux.HandleFunc("PUT /api/apps/mine", s.auth(s.handleMine))
	mux.HandleFunc("PUT /api/gpu/power", s.auth(s.handlePower))
	mux.HandleFunc("PUT /api/password", s.auth(s.handlePassword))
	if inst != nil {
		s.installRoutes(mux)
	}
	if short != nil {
		s.shortcutRoutes(mux)
	}
	if own != nil {
		s.toolRoutes(mux)
	}
	if conf.Browser {
		s.browser = browser.New()
		s.browserRoutes(mux)
	}
	// Refuses state-changing requests that come from other websites.
	csrf := http.NewCrossOriginProtection()
	s.Handler = csrf.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		frames := "'none'"
		if inst != nil || short != nil || own != nil {
			frames = "http: https:"
			if d := dashboardOrigin(r); d != "" {
				frames = d
			}
		}
		h.Set("Content-Security-Policy", "default-src 'self'; frame-src "+frames+"; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	}))
	return s
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	reply(w, code, map[string]string{"error": msg})
}

func read(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "The request is not valid.")
		return false
	}
	return true
}

func result(w http.ResponseWriter, err error) {
	var input monitor.InputError
	var wrong installs.InputError
	var wrong2 shortcuts.InputError
	switch {
	case err == nil:
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	case errors.Is(err, monitor.ErrConfirm):
		reply(w, http.StatusConflict, map[string]any{"error": err.Error(), "confirm": true})
	case errors.Is(err, monitor.ErrNotFound):
		fail(w, http.StatusNotFound, err.Error())
	case errors.As(err, &input), errors.As(err, &wrong), errors.As(err, &wrong2):
		fail(w, http.StatusBadRequest, err.Error())
	default:
		log.Print(err)
		fail(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.signedIn(r) {
			fail(w, http.StatusUnauthorized, "Please sign in.")
			return
		}
		next(w, r)
	}
}

func (s *Server) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookie)
	if err != nil {
		return false
	}
	return s.valid(c.Value)
}

// valid reports whether a session has not ended.
func (s *Server) valid(session string) bool {
	acc, err := s.store.Account()
	s.mu.Lock()
	defer s.mu.Unlock()
	ses, ok := s.sessions[session]
	return err == nil && ok && time.Now().Before(ses.expires) && ses.account == acc
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// blocked reports whether a client guessed wrong too often.
func (s *Server) blocked(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, f := range s.failed {
		if time.Since(f.since) > time.Duration(s.conf.LoginBlockMinutes)*time.Minute {
			delete(s.failed, k)
		}
	}
	return s.failed[ip].count >= s.conf.MaxLoginAttempts
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !read(w, r, &in) {
		return
	}
	ip := clientIP(r)
	select {
	case s.login <- struct{}{}:
		defer func() { <-s.login }()
	case <-r.Context().Done():
		return
	}
	if s.blocked(ip) {
		fail(w, http.StatusTooManyRequests, "Too many failed attempts. Wait a while and try again.")
		return
	}
	acc, err := s.store.Account()
	if err != nil || !acc.Check(in.Username, in.Password) {
		s.mu.Lock()
		f := s.failed[ip]
		s.failed[ip] = failures{f.count + 1, time.Now()}
		s.mu.Unlock()
		log.Printf("failed sign-in from %s", ip)
		fail(w, http.StatusUnauthorized, "Wrong username or password.")
		return
	}
	s.mu.Lock()
	delete(s.failed, ip)
	s.mu.Unlock()
	s.start(w, acc)
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) start(w http.ResponseWriter, acc store.Account) {
	token, life := rand.Text(), time.Duration(s.conf.SessionHours)*time.Hour
	s.mu.Lock()
	for k, v := range s.sessions {
		if time.Now().After(v.expires) {
			delete(s.sessions, k)
		}
	}
	s.sessions[token] = session{time.Now().Add(life), acc}
	s.mu.Unlock()
	s.setCookie(w, token, int(life.Seconds()))
}

func (s *Server) setCookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: value, Path: "/", MaxAge: age, HttpOnly: true,
		Secure: s.conf.Secure(), SameSite: http.SameSiteStrictMode})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookie); err == nil {
		s.mu.Lock()
		delete(s.sessions, c.Value)
		s.mu.Unlock()
	}
	s.setCookie(w, "", -1)
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// settings are the parts of config.conf the page needs.
type settings struct {
	Version         string `json:"version"`
	Title           string `json:"title"`
	RefreshSeconds  int    `json:"refresh_seconds"`
	HistoryMinutes  int    `json:"history_minutes"`
	AllowLimits     bool   `json:"allow_limits"`
	Terminal        bool   `json:"terminal"`
	Installs        bool   `json:"installs"`
	Shortcuts       bool   `json:"shortcuts"`
	ShortcutsUser   string `json:"shortcuts_user"`
	OwnApps         bool   `json:"own_apps"`
	Browser         bool   `json:"browser"`
	BrowserReady    bool   `json:"browser_ready"`
	Secure          bool   `json:"secure"`
	SelfSigned      bool   `json:"self_signed"`
	SSHPort         int    `json:"ssh_port"`
	GPULimitSeconds int    `json:"gpu_limit_seconds"`
}

func (s *Server) handleState(w http.ResponseWriter, _ *http.Request) {
	snap := s.mon.Snapshot()
	if snap == nil {
		fail(w, http.StatusServiceUnavailable, "Collecting the first measurements…")
		return
	}
	reply(w, http.StatusOK, struct {
		*monitor.Snapshot
		Settings settings `json:"settings"`
	}{snap, settings{s.Version, s.conf.Title, s.conf.RefreshSeconds, s.conf.HistoryMinutes, s.conf.AllowLimits, s.conf.Terminal, s.inst != nil, s.short != nil, s.conf.ShortcutsUser, s.own != nil, s.browser != nil, s.browser != nil && s.browser.Ready(), s.conf.Secure(), s.conf.Secure() && s.conf.TLSCert == "", s.conf.SSHPort, s.conf.GPULimitSeconds}})
}

func (s *Server) handleLimit(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID    string      `json:"id"`
		Limit model.Limit `json:"limit"`
		Force bool        `json:"force"`
	}
	if read(w, r, &in) {
		result(w, s.mon.SetLimit(in.ID, in.Limit, in.Force))
	}
}

func (s *Server) handleMine(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID   string `json:"id"`
		Mine bool   `json:"mine"`
	}
	if read(w, r, &in) {
		result(w, s.mon.SetMine(in.ID, in.Mine))
	}
}

func (s *Server) handlePower(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID    string  `json:"id"`
		Watts float64 `json:"watts"`
	}
	if read(w, r, &in) {
		result(w, s.mon.SetGPUPower(in.ID, in.Watts))
	}
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !read(w, r, &in) {
		return
	}
	acc, err := s.store.Account()
	if err != nil || !acc.Check(acc.Username, in.Current) {
		fail(w, http.StatusBadRequest, "The current password is wrong.")
		return
	}
	if in.New == "" {
		fail(w, http.StatusBadRequest, "The new password cannot be empty.")
		return
	}
	err = s.store.SetAccount(acc.Username, in.New)
	if err == nil {
		acc, err = s.store.Account()
	}
	if err == nil {
		s.start(w, acc)
	}
	result(w, err)
}
