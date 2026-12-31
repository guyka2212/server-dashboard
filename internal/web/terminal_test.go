package web

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/guyka2212/server-dashboard/internal/limits"
	"github.com/guyka2212/server-dashboard/internal/monitor"
	"github.com/guyka2212/server-dashboard/internal/store"
)

// sshServer is a tiny SSH server whose shell repeats what is typed. Calling
// rekey gives it a new host key.
type sshServer struct {
	port int
	conf atomic.Pointer[ssh.ServerConfig]
}

func (s *sshServer) rekey(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	conf := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if c.User() == "deploy" && string(pw) == "ssh secret" {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	conf.AddHostKey(signer)
	s.conf.Store(conf)
}

func newSSH(t *testing.T) *sshServer {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s := &sshServer{port: ln.Addr().(*net.TCPAddr).Port}
	s.rekey(t)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(c, s.conf.Load())
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, creqs, _ := nc.Accept()
					go func() {
						for r := range creqs {
							r.Reply(true, nil)
						}
					}()
					go io.Copy(ch, ch)
				}
			}()
		}
	}()
	return s
}

func TestTerminal(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccount("anna", "correct horse"); err != nil {
		t.Fatal(err)
	}
	conf := testConfig(t, "")
	web := httptest.NewServer(New(monitor.New(st, limits.New(), conf), st, conf, nil, nil, nil))
	defer web.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	url := web.URL + "/api/terminal"

	if _, r, err := websocket.Dial(ctx, url, nil); err == nil || r.StatusCode != http.StatusUnauthorized {
		t.Fatal("opened a terminal without signing in")
	}
	r, err := http.Post(web.URL+"/api/login", "application/json", strings.NewReader(`{"username":"anna","password":"correct horse"}`))
	if err != nil || r.StatusCode != 200 {
		t.Fatal(err)
	}
	r.Body.Close()
	h := http.Header{"Cookie": {r.Header.Get("Set-Cookie")}}
	evil := h.Clone()
	evil.Set("Origin", "https://evil.example")
	if _, r, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: evil}); err == nil || r.StatusCode != http.StatusForbidden {
		t.Fatal("another website opened a terminal")
	}
	proxied := h.Clone()
	proxied.Set("Origin", "https://name-8787.app.github.dev")
	if _, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: proxied}); err == nil {
		t.Fatal("another origin opened a terminal without a ticket")
	}
	q, _ := http.NewRequest("POST", web.URL+"/api/socket", nil)
	q.Header = h.Clone()
	r, err = http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Ticket string }
	json.NewDecoder(r.Body).Decode(&got)
	r.Body.Close()
	if ws, _, err := websocket.Dial(ctx, url+"?ticket="+got.Ticket, &websocket.DialOptions{HTTPHeader: proxied}); err != nil {
		t.Fatal("refused behind a proxy that changes Host: ", err)
	} else {
		ws.CloseNow()
	}
	if _, _, err := websocket.Dial(ctx, url+"?ticket="+got.Ticket, &websocket.DialOptions{HTTPHeader: proxied}); err == nil {
		t.Fatal("the ticket worked twice")
	}

	srv := newSSH(t)
	open := func(pw, trust string) (*websocket.Conn, notice) {
		t.Helper()
		ws, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: h})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(hello{Username: "deploy", Password: pw, Port: srv.port, Trust: trust, size: size{80, 24}})
		ws.Write(ctx, websocket.MessageText, b)
		_, b, err = ws.Read(ctx)
		var n notice
		if err != nil || json.Unmarshal(b, &n) != nil {
			t.Fatal(err)
		}
		return ws, n
	}
	if _, n := open("wrong", ""); n.Type != "error" || !strings.Contains(n.Message, "refused") {
		t.Errorf("wrong SSH password: %+v", n)
	}
	ws, n := open("ssh secret", "")
	if n.Type != "ready" {
		t.Fatalf("%+v", n)
	}
	ws.Write(ctx, websocket.MessageText, []byte(`{"cols":100,"rows":30}`))
	ws.Write(ctx, websocket.MessageBinary, []byte("uptime\n"))
	if kind, b, err := ws.Read(ctx); err != nil || kind != websocket.MessageBinary || string(b) != "uptime\n" {
		t.Errorf("%q %v", b, err)
	}
	// Changing the password signs everybody out, terminals included.
	if err := st.SetAccount("anna", "another password"); err != nil {
		t.Fatal(err)
	}
	for err == nil {
		_, _, err = ws.Read(ctx)
	}
	if ctx.Err() != nil {
		t.Error("the terminal stayed open after signing out")
	}
	r, err = http.Post(web.URL+"/api/login", "application/json", strings.NewReader(`{"username":"anna","password":"another password"}`))
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	h.Set("Cookie", r.Header.Get("Set-Cookie"))

	srv.rekey(t)
	_, n = open("ssh secret", "")
	if n.Type != "error" || n.Fingerprint == "" {
		t.Fatalf("a changed host key was accepted: %+v", n)
	}
	if _, n = open("ssh secret", n.Fingerprint); n.Type != "ready" {
		t.Errorf("a confirmed host key was refused: %+v", n)
	}
	if _, n = open("ssh secret", ""); n.Type != "ready" {
		t.Errorf("the confirmed host key was forgotten: %+v", n)
	}
}
