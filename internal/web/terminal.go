package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/guyka2212/server-dashboard/internal/store"
)

const maxTerminals = 10

// The browser sends hello first. After that, binary messages carry what is
// typed and printed, and text messages from the browser carry a new size.
type hello struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Port     int    `json:"port"`
	Trust    string `json:"trust"` // fingerprint of a changed host key to accept
	size
}

type size struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

func (z size) clamp() size {
	return size{min(max(z.Cols, 2), 1000), min(max(z.Rows, 1), 500)}
}

type notice struct {
	Type        string `json:"type"` // ready, error or exit
	Message     string `json:"message,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

type changedKey struct{ fingerprint string }

func (changedKey) Error() string {
	return "The SSH server of this machine has a different key than last time. That is normal after reinstalling SSH or the system. If you did not do that, do not continue."
}

// checkHostKey remembers the key seen first and refuses any other, so that
// the password is not handed to a program posing as the SSH server.
func (s *Server) checkHostKey(addr, trust string) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		got, known := string(ssh.MarshalAuthorizedKey(key)), ""
		s.store.View(func(d *store.Data) { known = d.SSHHostKeys[addr] })
		if got == known {
			return nil
		}
		if fp := ssh.FingerprintSHA256(key); known != "" && trust != fp {
			return changedKey{fp}
		}
		return s.store.Update(func(d *store.Data) { d.SSHHostKeys[addr] = got })
	}
}

func explain(err error) string {
	var changed changedKey
	var no refusal
	switch {
	case errors.As(err, &changed):
		return changed.Error()
	case errors.As(err, &no):
		return no.Error()
	case strings.Contains(err.Error(), "unable to authenticate"):
		return "SSH refused the sign-in. Check the username and password. Many servers do not let root sign in with a password, or allow no passwords at all (PasswordAuthentication in sshd_config)."
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		if runtime.GOOS == "windows" {
			return "No SSH server answers on this port. Install and start the \"OpenSSH Server\" optional feature of Windows."
		}
		return "No SSH server answers on this port. Install and start one, for example the openssh-server package."
	}
	return "SSH: " + err.Error()
}

// dial signs in to the SSH server of this machine, never of another one.
func (s *Server) dial(ctx context.Context, h hello) (*ssh.Client, error) {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(h.Port))
	conf := &ssh.ClientConfig{User: h.Username, HostKeyCallback: s.checkHostKey(addr, h.Trust),
		Auth: []ssh.AuthMethod{ssh.Password(h.Password),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, echos []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					if echos[i] {
						return nil, errors.New("the SSH server asks for more than a password")
					}
					answers[i] = h.Password
				}
				return answers, nil
			})}}
	d := net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, conf)
	if err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

const socketTicket = "/socket" // among the tickets for apps

// handleSocket gives the page a ticket for one connection. Other websites
// cannot read the answer.
func (s *Server) handleSocket(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(cookie)
	if err != nil {
		fail(w, http.StatusUnauthorized, "Please sign in.")
		return
	}
	reply(w, http.StatusOK, map[string]string{"ticket": s.ticket(socketTicket, c.Value)})
}

// fromPage reports whether a connection comes from the page of the dashboard,
// opened by the person who is signed in.
func (s *Server) fromPage(r *http.Request) bool {
	c, err := r.Cookie(cookie)
	word := r.URL.Query().Get("ticket")
	if err != nil || word == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.tickets[word]
	if !ok || p.app != socketTicket {
		return false
	}
	delete(s.tickets, word)
	return p.session == c.Value && time.Now().Before(p.expires)
}

func (s *Server) handleTerminal(w http.ResponseWriter, r *http.Request) {
	select {
	case s.terminals <- struct{}{}:
		defer func() { <-s.terminals }()
	default:
		fail(w, http.StatusTooManyRequests, "Too many terminals are open.")
		return
	}
	// Connections from other websites are refused. Normally that is done by
	// comparing Origin and Host, which fails behind proxies that change Host
	// (GitHub Codespaces), so the page also brings a ticket.
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: s.fromPage(r)})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	say := func(n notice) {
		b, _ := json.Marshal(n)
		c, done := context.WithTimeout(ctx, 10*time.Second)
		defer done()
		ws.Write(c, websocket.MessageText, b)
	}

	var h hello
	first, done := context.WithTimeout(ctx, 30*time.Second)
	_, b, err := ws.Read(first)
	done()
	if err != nil {
		return
	}
	if json.Unmarshal(b, &h) != nil || h.Username == "" || h.Port < 1 || h.Port > 65535 {
		say(notice{Type: "error", Message: "Enter a username and a valid port."})
		return
	}
	client, err := s.dial(ctx, h)
	h.Password = ""
	if err != nil {
		log.Printf("terminal: SSH sign-in as %q from %s failed", h.Username, clientIP(r))
		n := notice{Type: "error", Message: explain(err)}
		var changed changedKey
		if errors.As(err, &changed) {
			n.Fingerprint = changed.fingerprint
		}
		say(n)
		return
	}
	defer client.Close()
	log.Printf("terminal: %q signed in over SSH from %s", h.Username, clientIP(r))

	sess, stdin, stdout, err := shell(client, h.clamp())
	if err != nil {
		say(notice{Type: "error", Message: explain(err)})
		return
	}
	defer sess.Close()
	say(notice{Type: "ready"})

	// Keyboard and window size.
	go func() {
		defer cancel()
		for {
			kind, b, err := ws.Read(ctx)
			if err != nil {
				return
			}
			if kind == websocket.MessageBinary {
				if _, err := stdin.Write(b); err != nil {
					return
				}
				continue
			}
			var z size
			if json.Unmarshal(b, &z) == nil {
				z = z.clamp()
				sess.WindowChange(z.Rows, z.Cols)
			}
		}
	}()
	// Signing out of the dashboard closes its terminals too.
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				client.Close() // ends the reading loop below
				return
			case <-t.C:
				c, done := context.WithTimeout(ctx, 20*time.Second)
				err := ws.Ping(c)
				done()
				if err != nil || !s.signedIn(r) {
					cancel()
				}
			}
		}
	}()
	buf := make([]byte, 32<<10)
	for {
		n, err := stdout.Read(buf)
		if n > 0 {
			c, done := context.WithTimeout(ctx, 30*time.Second)
			werr := ws.Write(c, websocket.MessageBinary, buf[:n])
			done()
			if werr != nil {
				return
			}
		}
		if err != nil {
			say(notice{Type: "exit"})
			ws.Close(websocket.StatusNormalClosure, "")
			return
		}
	}
}

func shell(c *ssh.Client, z size) (*ssh.Session, io.WriteCloser, io.Reader, error) {
	sess, err := c.NewSession()
	if err != nil {
		return nil, nil, nil, err
	}
	in, err1 := sess.StdinPipe()
	out, err2 := sess.StdoutPipe() // with a terminal, errors arrive here as well
	err = errors.Join(err1, err2)
	if err == nil {
		err = sess.RequestPty("xterm-256color", z.Rows, z.Cols, ssh.TerminalModes{ssh.ECHO: 1})
	}
	if err == nil {
		err = sess.Shell()
	}
	if err != nil {
		sess.Close()
		return nil, nil, nil, err
	}
	return sess, in, out, nil
}
