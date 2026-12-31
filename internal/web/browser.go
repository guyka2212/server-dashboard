package web

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/coder/websocket"

	"github.com/guyka2212/server-dashboard/internal/browser"
	"github.com/guyka2212/server-dashboard/internal/installs"
)

const maxViews = 5

func (s *Server) browserRoutes(mux *http.ServeMux) {
	views := make(chan struct{}, maxViews)
	mux.HandleFunc("GET /api/browser", s.auth(func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, s.browser.Status())
	}))
	mux.HandleFunc("POST /api/browser/install", s.auth(func(w http.ResponseWriter, _ *http.Request) {
		result(w, s.browser.Install())
	}))
	mux.HandleFunc("GET /api/browser/connect", s.auth(func(w http.ResponseWriter, r *http.Request) {
		select {
		case views <- struct{}{}:
			defer func() { <-views }()
			s.handleBrowser(w, r)
		default:
			fail(w, http.StatusTooManyRequests, "The browser is open in too many places.")
		}
	}))
}

// StopBrowser ends the browser of the server.
func (s *Server) StopBrowser() {
	if s.browser != nil {
		s.browser.Stop()
	}
}

// keyHash is how Chromium wants to know which certificate to accept.
func keyHash(c tls.Certificate) string {
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		return ""
	}
	h := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	return base64.StdEncoding.EncodeToString(h[:])
}

// pageOf returns the address of an app, a tool or a shortcut on the server itself.
func (s *Server) pageOf(id, session string) (string, error) {
	s.windowMu.Lock()
	all := append(s.shortcutWindows(), s.toolWindows()...)
	s.windowMu.Unlock()
	if s.inst != nil {
		all = append(all, s.inst.Windows()...)
	}
	i := slices.IndexFunc(all, func(w installs.Window) bool { return w.App == id })
	if i < 0 {
		return "", installs.InputError("This app has no page.")
	}
	win := all[i]
	if !win.Tool {
		host, port, _ := net.SplitHostPort(win.Target)
		if host == "127.0.0.1" {
			// A name for each app, or they would share their cookies. All names
			// that end with localhost are this computer.
			host = id + ".localhost"
		}
		return "http://" + net.JoinHostPort(host, port) + win.Path, nil
	}
	// ServerDash serves the pages of tools itself.
	host, port, _ := net.SplitHostPort(win.Listen)
	if ip := net.ParseIP(host); host == "" || ip != nil && (ip.IsUnspecified() || ip.IsLoopback()) {
		host = "localhost"
	}
	scheme := "http"
	if s.tls != nil {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(host, port) + openPath + "?ticket=" + s.ticket(id, session), nil
}

// The page sends actions as text. It gets updates as text and pictures as
// binary messages.
func (s *Server) handleBrowser(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(cookie)
	if err != nil {
		return
	}
	// See handleTerminal.
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: s.fromPage(r)})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	say := func(u browser.Update) error {
		kind, b := websocket.MessageBinary, u.Frame
		if b == nil {
			kind = websocket.MessageText
			b, _ = json.Marshal(u)
		}
		c, done := context.WithTimeout(ctx, 30*time.Second)
		defer done()
		return ws.Write(c, kind, b)
	}

	var first browser.Action
	soon, done := context.WithTimeout(ctx, 30*time.Second)
	_, b, err := ws.Read(soon)
	done()
	if err != nil || json.Unmarshal(b, &first) != nil || first.Do != "size" {
		return
	}
	view, err := s.browser.Open(ctx, first.Width, first.Height, first.Scale)
	if err != nil {
		say(browser.Update{Type: "error", Text: err.Error()})
		return
	}
	defer view.Close()
	log.Printf("browser: opened from %s", clientIP(r))
	if say(browser.Update{Type: "ready"}) != nil {
		return
	}

	wrong := make(chan string, 8)
	go func() {
		defer cancel()
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				return
			}
			var a browser.Action
			if json.Unmarshal(b, &a) != nil {
				continue
			}
			if a.Do == "new" || a.Do == "go" {
				if a.App != "" {
					a.URL, err = s.pageOf(a.App, c.Value)
				} else {
					a.URL, err = browser.Address(a.URL)
				}
				if err != nil {
					select {
					case wrong <- err.Error():
					default:
					}
					continue
				}
			}
			view.Do(a)
		}
	}()
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case <-view.Done:
			say(browser.Update{Type: "error", Text: "The browser on the server has stopped."})
			return
		case text := <-wrong:
			err = say(browser.Update{Type: "note", Text: text})
		case u := <-view.Out:
			err = say(u)
		case <-t.C:
			c, done := context.WithTimeout(ctx, 20*time.Second)
			err = ws.Ping(c)
			done()
			if !s.signedIn(r) {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
