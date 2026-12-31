package web

import (
	"crypto/rand"
	"crypto/tls"
	"errors"
	"html"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/guyka2212/server-dashboard/internal/installs"
)

// Every installed app with a page gets a port of its own, on which ServerDash
// passes the page on to people who are signed in. The app itself does not have
// to be reachable from outside, and the page can be shown inside the dashboard.

const (
	ownCookies = "serverdash_"
	ownPath    = "/.serverdash/"
	openPath   = ownPath + "open"
)

// pass lets a browser open one app, as long as its session is valid.
type pass struct {
	app, session string
	expires      time.Time
}

type window struct {
	installs.Window
	srv *http.Server
}

// ShowWindows starts serving the pages of the installed apps, and keeps up
// with changes.
func (s *Server) ShowWindows(conf *tls.Config) {
	s.tls = conf
	if s.browser != nil && conf != nil && len(conf.Certificates) > 0 {
		s.browser.Trust = keyHash(conf.Certificates[0])
	}
	if s.inst != nil {
		s.inst.OnChange(s.syncWindows)
	}
	s.syncWindows()
}

func (s *Server) syncWindows() {
	s.windowMu.Lock()
	defer s.windowMu.Unlock()
	all := append(s.shortcutWindows(), s.toolWindows()...)
	if s.inst != nil {
		all = append(all, s.inst.Windows()...)
	}
	want := map[string]installs.Window{}
	for _, w := range all {
		want[w.App] = w
	}
	for id, w := range s.windows {
		if want[id] != w.Window {
			w.srv.Close()
			delete(s.windows, id)
		}
	}
	for id, w := range want {
		if s.windows[id] != nil {
			continue
		}
		ln, err := net.Listen("tcp", w.Listen)
		if err != nil {
			if !s.noWindow[id] { // tried again and again
				log.Printf("the window of %s: %v", id, err)
			}
			s.noWindow[id] = true
			continue
		}
		delete(s.noWindow, id)
		if s.tls != nil {
			ln = tls.NewListener(ln, s.tls)
		}
		srv := &http.Server{Handler: s.windowHandler(w), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
			ErrorLog: log.New(quiet{}, "", 0)}
		s.windows[id] = &window{w, srv}
		go srv.Serve(ln)
	}
}

type quiet struct{}

func (quiet) Write(p []byte) (int, error) { return len(p), nil }

// ticket returns a word that opens an app once, within a minute.
func (s *Server) ticket(app, session string) string {
	t := rand.Text()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, p := range s.tickets {
		if time.Now().After(p.expires) {
			delete(s.tickets, k)
		}
	}
	for k, p := range s.passes {
		if _, ok := s.sessions[p.session]; !ok {
			delete(s.passes, k)
		}
	}
	s.tickets[t] = pass{app, session, time.Now().Add(time.Minute)}
	return t
}

func page(w http.ResponseWriter, code int, title, text, head string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	w.Write([]byte(`<!DOCTYPE html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width">` + head + `<title>` + html.EscapeString(title) +
		`</title><style>:root{color-scheme:dark}body{margin:0;min-height:100vh;display:grid;place-content:center;text-align:center;padding:20px;box-sizing:border-box;background:#0b0b0b;color:#efefef;font:15px/1.5 system-ui,sans-serif}h1{font-size:20px;margin:0}p{color:#9c9c9c;margin:8px 0 0}</style><h1>` +
		html.EscapeString(title) + `</h1><p>` + html.EscapeString(text) + `</p></html>`))
}

var frameAncestors = regexp.MustCompile(`(?i)(^|;)\s*frame-ancestors[^;]*`)

func (s *Server) windowHandler(w installs.Window) http.Handler {
	name := ownCookies + "app_" + strings.ReplaceAll(w.App, "-", "_")
	target := &url.URL{Scheme: "http", Host: w.Target}
	proxy := &httputil.ReverseProxy{
		FlushInterval: -1,
		ErrorLog:      log.New(quiet{}, "", 0),
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host // apps compare it with the origin
			// Without X-Forwarded-For; Home Assistant refuses it from strangers.
			if r.In.TLS != nil {
				r.Out.Header.Set("X-Forwarded-Proto", "https")
			} else if p := r.In.Header.Get("X-Forwarded-Proto"); p != "" {
				r.Out.Header.Set("X-Forwarded-Proto", p)
			}
			// An app must not see the cookies that sign in to ServerDash.
			r.Out.Header.Del("Cookie")
			for _, c := range r.In.Cookies() {
				if !strings.HasPrefix(c.Name, ownCookies) {
					r.Out.AddCookie(c)
				}
			}
		},
		ModifyResponse: func(r *http.Response) error {
			h := r.Header
			h.Del("X-Frame-Options")
			for i, v := range h["Content-Security-Policy"] {
				h["Content-Security-Policy"][i] = strings.Trim(frameAncestors.ReplaceAllString(v, ""), "; ")
			}
			// Only the dashboard may show the page inside another one.
			if from := dashboardOrigin(r.Request); from != "" {
				h.Add("Content-Security-Policy", "frame-ancestors "+from)
			}
			set := h["Set-Cookie"]
			h.Del("Set-Cookie")
			for _, c := range set {
				if !strings.HasPrefix(strings.TrimSpace(c), ownCookies) {
					h.Add("Set-Cookie", c)
				}
			}
			// The app does not know that the browser uses HTTPS.
			if to, err := url.Parse(h.Get("Location")); err == nil && to.Scheme == "http" && to.Host == r.Request.Host && r.Request.Header.Get("X-Forwarded-Proto") == "https" {
				to.Scheme = "https"
				h.Set("Location", to.String())
			}
			return nil
		},
		ErrorHandler: func(rw http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, r.Context().Err()) && r.Context().Err() != nil {
				return
			}
			page(rw, http.StatusBadGateway, "Not ready yet", "The app is starting or stopped. This page tries again by itself.", `<meta http-equiv="refresh" content="4">`)
		},
	}
	var serve http.Handler = proxy
	if w.Tool {
		serve = s.toolPage(w.App)
	}
	api := s.toolAPI(w.App)
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == openPath {
			s.openWindow(rw, r, w, name)
			return
		}
		c, err := r.Cookie(name)
		if err == nil {
			s.mu.Lock()
			p, ok := s.passes[c.Value]
			s.mu.Unlock()
			if ok && p.app == w.App && s.valid(p.session) {
				if strings.HasPrefix(r.URL.Path, ownPath) {
					api.ServeHTTP(rw, r)
					return
				}
				serve.ServeHTTP(rw, r)
				return
			}
		}
		rw.Header().Set("X-Frame-Options", "SAMEORIGIN")
		page(rw, http.StatusUnauthorized, "Please open this app from ServerDash", "Sign in to ServerDash and click the app there.", "")
	})
}

func (s *Server) openWindow(rw http.ResponseWriter, r *http.Request, w installs.Window, name string) {
	word := r.URL.Query().Get("ticket")
	s.mu.Lock()
	p, ok := s.tickets[word]
	delete(s.tickets, word)
	s.mu.Unlock()
	if !ok || p.app != w.App || time.Now().After(p.expires) || !s.valid(p.session) {
		page(rw, http.StatusUnauthorized, "This link was already used", "Close the window and open the app again.", "")
		return
	}
	key := rand.Text()
	s.mu.Lock()
	s.passes[key] = p
	s.mu.Unlock()
	http.SetCookie(rw, &http.Cookie{Name: name, Value: key, Path: "/", HttpOnly: true, Secure: s.conf.Secure(), SameSite: http.SameSiteLaxMode})
	rw.Header().Set("Cache-Control", "no-store")
	rw.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(rw, r, w.Path, http.StatusSeeOther)
}

var hostRe = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)

// dashboardOrigin is the address of the dashboard as the browser that sent r
// sees it, if it can be told.
func dashboardOrigin(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil || !hostRe.MatchString(host) {
		return "" // such as a GitHub Codespace, where every port is a host
	}
	// Any port, because a tunnel may use a different one.
	return "http://" + host + ":* https://" + host + ":*"
}
