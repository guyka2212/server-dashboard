package web

import (
	"cmp"
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os/user"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/guyka2212/server-dashboard/internal/installs"
	"github.com/guyka2212/server-dashboard/internal/shortcuts"
)

const shortcutWindow = "shortcut-" // and the ID, among the windows

func (s *Server) shortcutRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/shortcuts", s.auth(func(w http.ResponseWriter, _ *http.Request) {
		list, err := s.short.Status()
		if err != nil {
			result(w, err)
			return
		}
		s.syncWindows()
		reply(w, http.StatusOK, list)
	}))
	mux.HandleFunc("POST /api/shortcuts", s.auth(s.handleSaveShortcut))
	mux.HandleFunc("DELETE /api/shortcuts/{id}", s.auth(func(w http.ResponseWriter, r *http.Request) {
		result(w, s.short.Delete(r.PathValue("id")))
	}))
	mux.HandleFunc("POST /api/shortcuts/{id}/start", s.auth(func(w http.ResponseWriter, r *http.Request) {
		result(w, s.short.Start(r.PathValue("id")))
	}))
	mux.HandleFunc("POST /api/shortcuts/{id}/stop", s.auth(func(w http.ResponseWriter, r *http.Request) {
		result(w, s.short.Stop(r.PathValue("id")))
	}))
	mux.HandleFunc("GET /api/shortcuts/{id}/output", s.auth(func(w http.ResponseWriter, r *http.Request) {
		text, err := s.short.Output(r.PathValue("id"))
		if err != nil {
			result(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"output": strings.ToValidUTF8(installs.Plain(text), "?")})
	}))
	mux.HandleFunc("POST /api/shortcuts/{id}/open", s.auth(func(w http.ResponseWriter, r *http.Request) {
		s.open(w, r, shortcutWindow+r.PathValue("id"))
	}))
}

// handleSaveShortcut adds or changes a shortcut. Whoever can choose commands
// controls the account that runs them, so the ServerDash password is not
// enough: the user signs in to that account, or the administrator of the
// server has chosen one in config.conf.
func (s *Server) handleSaveShortcut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Commands string `json:"commands"`
		Port     int    `json:"port"`
		Username string `json:"username"`
		Password string `json:"password"`
		SSHPort  int    `json:"ssh_port"`
		Trust    string `json:"trust"`
	}
	if !read(w, r, &in) {
		return
	}
	sc := shortcuts.Shortcut{ID: in.ID, Name: in.Name, Commands: in.Commands, Port: in.Port, User: s.conf.ShortcutsUser}
	if err := sc.Check(); err != nil {
		result(w, err)
		return
	}
	if sc.User == "" {
		name, err := s.proveAccount(r.Context(), hello{Username: in.Username, Password: in.Password, Port: in.SSHPort, Trust: in.Trust})
		if err != nil {
			log.Printf("shortcut: SSH sign-in as %q from %s failed", in.Username, clientIP(r))
			var changed changedKey
			errors.As(err, &changed)
			reply(w, http.StatusBadRequest, map[string]string{"error": explain(err), "fingerprint": changed.fingerprint})
			return
		}
		sc.User = name
	}
	sc, err := s.short.Save(sc)
	if err == nil {
		log.Printf("shortcut %q of the account %q was saved from %s", sc.Name, sc.User, clientIP(r))
	}
	result(w, err)
}

type refusal string

func (e refusal) Error() string { return string(e) }

// proveAccount checks the password of an account of the server with SSH.
func (s *Server) proveAccount(ctx context.Context, h hello) (string, error) {
	if h.Username == "" || h.Port < 1 || h.Port > 65535 {
		return "", refusal("Enter your username on the server and a valid SSH port.")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c, err := s.dial(ctx, h)
	if err != nil {
		return "", err
	}
	defer c.Close()
	if runtime.GOOS != "windows" {
		return h.Username, nil
	}
	// On Windows the commands run as the account of ServerDash itself, so
	// this has to be an administrator.
	sess, err := c.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	out, err := sess.Output("whoami /groups")
	if err != nil || !strings.Contains(string(out), "S-1-16-12288") && !strings.Contains(string(out), "S-1-16-16384") {
		return "", refusal("On Windows this has to be an administrator, because the commands run with all rights.")
	}
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

func (s *Server) shortcutWindows() []installs.Window {
	if s.short == nil {
		return nil
	}
	list, err := s.short.Status()
	if err != nil {
		log.Print("shortcuts: ", err)
	}
	host, _, _ := net.SplitHostPort(s.conf.Listen)
	var out []installs.Window
	for _, x := range list {
		if x.Window > 0 {
			// "localhost" because some programs only listen on ::1.
			out = append(out, installs.Window{App: shortcutWindow + x.ID, Title: x.Name, Listen: net.JoinHostPort(host, strconv.Itoa(x.Window)),
				Target: net.JoinHostPort("localhost", strconv.Itoa(x.Port)), Path: "/"})
		}
	}
	return out
}

// PortNames returns names for the ports of the windows.
func (s *Server) PortNames() map[uint32]string {
	s.windowMu.Lock()
	defer s.windowMu.Unlock()
	out := map[uint32]string{}
	for _, w := range s.windows {
		_, port, _ := net.SplitHostPort(w.Listen)
		n, _ := strconv.Atoi(port)
		out[uint32(n)] = cmp.Or(w.Title, w.App) + " (window)"
	}
	return out
}
