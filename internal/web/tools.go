package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/guyka2212/server-dashboard/internal/installs"
	"github.com/guyka2212/server-dashboard/internal/model"
	"github.com/guyka2212/server-dashboard/internal/shortcuts"
	"github.com/guyka2212/server-dashboard/internal/store"
)

// Tools are pages of the user that extend ServerDash. Each has a window of its
// own, so it cannot use the dashboard itself, only what its app.json asks for.

const (
	maxCommands  = 10
	maxOutput    = 1 << 20
	commandLimit = 5 * time.Minute
)

// toolWindows remembers which port the window of each tool has.
type toolWindows map[string]int

func (s *Server) toolsFile() string { return filepath.Join(s.store.Dir(), "tools.json") }

// toolWindows lists the pages of the tools. windowMu is held.
func (s *Server) toolWindows() []installs.Window {
	list, _ := s.own.List()
	if len(list) == 0 {
		return nil
	}
	if s.tools == nil {
		s.tools = toolWindows{}
		b, err := os.ReadFile(s.toolsFile())
		if err == nil {
			err = json.Unmarshal(b, &s.tools)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Print("tools: ", err)
		}
	}
	host, _, _ := net.SplitHostPort(s.conf.Listen)
	var out []installs.Window
	changed, used := false, map[int]bool{}
	if s.inst != nil {
		s.inst.Taken(used)
	}
	for _, w := range s.shortcutWindows() {
		_, port, _ := net.SplitHostPort(w.Listen)
		n, _ := strconv.Atoi(port)
		used[n] = true
	}
	for id, p := range s.tools {
		if used[p] { // an app or a shortcut has it as well
			delete(s.tools, id)
			changed = true
		}
		used[p] = true
	}
	for _, o := range list {
		if !o.Tool {
			continue
		}
		p := s.tools[o.ID]
		for n := s.conf.InstallsPort; p == 0 && n < min(s.conf.InstallsPort+400, 65536); n++ {
			if !used[n] && installs.Free("tcp", n) {
				p, used[n], changed = n, true, true
				s.tools[o.ID] = n
			}
		}
		if p > 0 {
			out = append(out, installs.Window{App: o.ID, Title: o.Name, Listen: net.JoinHostPort(host, strconv.Itoa(p)), Path: "/", Tool: true})
		}
	}
	if changed {
		b, err := json.Marshal(s.tools)
		if err == nil {
			err = store.WriteFile(s.toolsFile(), b)
		}
		if err != nil {
			log.Print("tools: ", err)
		}
	}
	return out
}

type toolInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
	Logo bool   `json:"logo"`
}

func (s *Server) toolRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tools", s.auth(func(w http.ResponseWriter, _ *http.Request) {
		list, problems := s.own.List()
		s.syncWindows()
		out := struct {
			Dir      string             `json:"dir"`
			Tools    []toolInfo         `json:"tools"`
			Problems []installs.Problem `json:"problems"`
		}{s.own.Dir, []toolInfo{}, append([]installs.Problem{}, problems...)}
		for _, o := range list {
			if o.Tool {
				out.Tools = append(out.Tools, toolInfo{o.ID, o.Name, o.Text, o.Logo != ""})
			}
		}
		reply(w, http.StatusOK, out)
	}))
	mux.HandleFunc("POST /api/tools/{id}/open", s.auth(func(w http.ResponseWriter, r *http.Request) { s.open(w, r, r.PathValue("id")) }))
	mux.HandleFunc("GET /api/own/{id}/logo", s.auth(func(w http.ResponseWriter, r *http.Request) {
		o := s.own.Get(r.PathValue("id"))
		if o == nil || o.Logo == "" {
			fail(w, http.StatusNotFound, "There is no logo.")
			return
		}
		// A drawing can contain scripts, which must not run as the dashboard.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox")
		serveInside(w, r, o.Dir, o.Logo)
	}))
}

// serveInside sends a file, but none that a link leads to outside of dir.
func serveInside(w http.ResponseWriter, r *http.Request, dir, name string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	http.ServeFileFS(w, r, root.FS(), name)
}

// toolPage serves the web folder of a tool.
func (s *Server) toolPage(id string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o := s.own.Get(id)
		if o == nil || !o.Tool {
			page(w, http.StatusNotFound, "This tool is not available", "Its folder is gone or its app.json has a mistake. Fast installs shows which one.", "")
			return
		}
		root, err := os.OpenRoot(filepath.Join(o.Dir, "web"))
		if err != nil {
			page(w, http.StatusNotFound, "This tool is not available", "Its folder web cannot be read.", "")
			return
		}
		defer root.Close()
		w.Header().Set("Cache-Control", "no-cache") // so that changes are seen at once
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if from := dashboardOrigin(r); from != "" {
			w.Header().Set("Content-Security-Policy", "frame-ancestors "+from)
		}
		http.FileServerFS(root.FS()).ServeHTTP(w, r)
	})
}

// toolAPI is what the page of the user's own app or tool can use. The
// permissions are looked up each time, so taking one away works at once.
func (s *Server) toolAPI(id string) http.Handler {
	mux := http.NewServeMux()
	may := func(permission string, next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			o := s.own.Get(id)
			if o == nil || !slices.Contains(o.Permissions, permission) {
				fail(w, http.StatusForbidden, `Add "`+permission+`" to "permissions" in app.json first.`)
				return
			}
			next(w, r)
		}
	}
	helper := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			files, _ := fs.Sub(static, "static/tool")
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, files, name)
		}
	}
	mux.HandleFunc("GET "+ownPath+"tool.js", helper("tool.js"))
	mux.HandleFunc("GET "+ownPath+"tool.css", helper("tool.css"))
	const api = ownPath + "api/"
	mux.HandleFunc("GET "+api+"status", may("status", func(w http.ResponseWriter, _ *http.Request) {
		snap := s.mon.Snapshot()
		if snap == nil {
			fail(w, http.StatusServiceUnavailable, "Collecting the first measurements…")
			return
		}
		reply(w, http.StatusOK, snap)
	}))
	mux.HandleFunc("POST "+api+"limit", may("limits", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID    string      `json:"id"`
			Limit model.Limit `json:"limit"`
		}
		if read(w, r, &in) {
			result(w, s.mon.SetLimit(in.ID, in.Limit, false))
		}
	}))
	short := func(next http.HandlerFunc) http.HandlerFunc {
		return may("shortcuts", func(w http.ResponseWriter, r *http.Request) {
			if s.short == nil {
				fail(w, http.StatusNotFound, "Shortcuts are switched off in config.conf.")
				return
			}
			next(w, r)
		})
	}
	mux.HandleFunc("GET "+api+"shortcuts", short(func(w http.ResponseWriter, _ *http.Request) { answer(w)(s.short.Status()) }))
	mux.HandleFunc("POST "+api+"shortcuts/{id}/start", short(func(w http.ResponseWriter, r *http.Request) { result(w, s.short.Start(r.PathValue("id"))) }))
	mux.HandleFunc("POST "+api+"shortcuts/{id}/stop", short(func(w http.ResponseWriter, r *http.Request) { result(w, s.short.Stop(r.PathValue("id"))) }))
	mux.HandleFunc("POST "+api+"run/{name}", func(w http.ResponseWriter, r *http.Request) { s.runCommand(w, r, id) })
	mux.HandleFunc(ownPath, func(w http.ResponseWriter, _ *http.Request) { fail(w, http.StatusNotFound, "There is nothing here.") })
	// Pages of other apps and websites must not use this one's permissions.
	return http.NewCrossOriginProtection().Handler(mux)
}

// limited keeps the first part of what a command prints.
type limited struct{ bytes.Buffer }

func (l *limited) Write(p []byte) (int, error) {
	l.Buffer.Write(p[:min(len(p), max(0, maxOutput-l.Len()))])
	return len(p), nil
}

// runCommand runs a command from app.json. The page can only choose which one
// and what it reads as input.
func (s *Server) runCommand(w http.ResponseWriter, r *http.Request, id string) {
	o, name := s.own.Get(id), r.PathValue("name")
	if o == nil || len(o.Commands[name]) == 0 {
		fail(w, http.StatusNotFound, `There is no command "`+name+`" in app.json.`)
		return
	}
	input, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxOutput))
	if err != nil {
		fail(w, http.StatusBadRequest, "The input is too long.")
		return
	}
	select {
	case s.commands <- struct{}{}:
		defer func() { <-s.commands }()
	default:
		fail(w, http.StatusTooManyRequests, "Too many commands are running. Try again in a moment.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), commandLimit)
	defer cancel()
	cmd, err := shortcuts.Command(ctx, o.User, o.Dir, o.Commands[name])
	if err != nil {
		result(w, err)
		return
	}
	var out limited
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(input), &out, &out
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case r.Context().Err() != nil:
		return // the page was closed
	case ctx.Err() != nil:
		fail(w, http.StatusGatewayTimeout, "The command took longer than 5 minutes and was stopped.")
		return
	case err != nil && !errors.As(err, &exit):
		fail(w, http.StatusBadRequest, "The command could not start: "+err.Error())
		return
	}
	reply(w, http.StatusOK, map[string]any{"code": cmd.ProcessState.ExitCode(), "output": strings.ToValidUTF8(out.String(), "?")})
}
