package web

import (
	"net"
	"net/http"
	"strconv"

	"github.com/guyka2212/server-dashboard/internal/installs"
)

func (s *Server) installRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/installs", s.auth(func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, s.inst.Overview())
	}))
	mux.HandleFunc("POST /api/installs/docker", s.auth(func(w http.ResponseWriter, _ *http.Request) {
		result(w, s.inst.InstallDocker())
	}))
	mux.HandleFunc("GET /api/installs/{id}/ports", s.auth(func(w http.ResponseWriter, r *http.Request) {
		answer(w)(s.inst.Suggest(r.PathValue("id")))
	}))
	mux.HandleFunc("GET /api/installs/{id}/secrets", s.auth(func(w http.ResponseWriter, r *http.Request) {
		answer(w)(s.inst.Secrets(r.PathValue("id")))
	}))
	mux.HandleFunc("PUT /api/installs/{id}", s.auth(func(w http.ResponseWriter, r *http.Request) {
		var in installs.Request
		if read(w, r, &in) {
			result(w, s.inst.Install(r.PathValue("id"), in))
		}
	}))
	mux.HandleFunc("POST /api/installs/{id}/remove", s.auth(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Files bool `json:"files"`
		}
		if read(w, r, &in) {
			result(w, s.inst.Remove(r.PathValue("id"), in.Files))
		}
	}))
	mux.HandleFunc("POST /api/installs/{id}/run", s.auth(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			What string `json:"what"`
		}
		if !read(w, r, &in) {
			return
		}
		if in.What == "update" {
			result(w, s.inst.Update(r.PathValue("id")))
			return
		}
		result(w, s.inst.Run(r.PathValue("id"), in.What))
	}))
	mux.HandleFunc("GET /api/installs/{id}/logs", s.auth(func(w http.ResponseWriter, r *http.Request) {
		logs, answer, busy, err := s.inst.Logs(r.Context(), r.PathValue("id"))
		if err != nil {
			if r.Context().Err() != nil {
				return // the window was closed
			}
			result(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"logs": logs, "answer": answer, "busy": busy})
	}))
	mux.HandleFunc("POST /api/installs/{id}/command", s.auth(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Line string `json:"line"`
		}
		if read(w, r, &in) {
			result(w, s.inst.Command(r.PathValue("id"), in.Line))
		}
	}))
	mux.HandleFunc("POST /api/installs/{id}/open", s.auth(func(w http.ResponseWriter, r *http.Request) { s.open(w, r, r.PathValue("id")) }))
}

func answer(w http.ResponseWriter) func(any, error) {
	return func(v any, err error) {
		if err != nil {
			result(w, err)
			return
		}
		reply(w, http.StatusOK, v)
	}
}

// open tells the page where the window of an app is.
func (s *Server) open(w http.ResponseWriter, r *http.Request, id string) {
	s.windowMu.Lock()
	win := s.windows[id]
	s.windowMu.Unlock()
	if win == nil {
		fail(w, http.StatusNotFound, "This app has no page, or its port is in use by another program.")
		return
	}
	c, err := r.Cookie(cookie)
	if err != nil {
		fail(w, http.StatusUnauthorized, "Please sign in.")
		return
	}
	_, port, _ := net.SplitHostPort(win.Listen)
	n, _ := strconv.Atoi(port)
	reply(w, http.StatusOK, map[string]any{"port": n, "secure": s.conf.Secure(), "path": openPath + "?ticket=" + s.ticket(id, c.Value)})
}
