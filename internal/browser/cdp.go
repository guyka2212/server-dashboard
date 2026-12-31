package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
)

// Chromium is controlled over its standard input and output, so there is no
// port through which others on the server could use it.
// https://chromedevtools.github.io/devtools-protocol/

type message struct {
	ID      int             `json:"id,omitempty"`
	Session string          `json:"sessionId,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type obj = map[string]any

var errStopped = errors.New("the browser has stopped")

type pipe struct {
	out  io.Writer
	done chan struct{} // closed when Chromium has ended

	mu   sync.Mutex
	next int
	wait map[int]chan message
}

func newPipe(out io.Writer) *pipe {
	return &pipe{out: out, done: make(chan struct{}), wait: map[int]chan message{}}
}

// read calls event for everything Chromium reports, until it ends. event must
// not wait for an answer.
func (p *pipe) read(in io.Reader, event func(message)) {
	defer close(p.done)
	r := bufio.NewReaderSize(in, 1<<20)
	for {
		b, err := r.ReadBytes(0)
		if err != nil {
			return
		}
		var m message
		if json.Unmarshal(b[:len(b)-1], &m) != nil {
			continue
		}
		if m.ID == 0 {
			event(m)
			continue
		}
		p.mu.Lock()
		c := p.wait[m.ID]
		delete(p.wait, m.ID)
		p.mu.Unlock()
		if c != nil {
			c <- m
		}
	}
}

func (p *pipe) write(session, method string, params obj, c chan message) (int, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return 0, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next++
	b, err := json.Marshal(message{ID: p.next, Session: session, Method: method, Params: raw})
	if err != nil {
		return 0, err
	}
	if c != nil {
		p.wait[p.next] = c
	}
	_, err = p.out.Write(append(b, 0))
	return p.next, err
}

// send does not wait for the answer.
func (p *pipe) send(session, method string, params obj) { p.write(session, method, params, nil) }

// call waits for the answer and stores it in result, which may be nil.
func (p *pipe) call(ctx context.Context, session, method string, params obj, result any) error {
	c := make(chan message, 1)
	id, err := p.write(session, method, params, c)
	if err == nil {
		select {
		case m := <-c:
			if m.Error != nil {
				return errors.New(m.Error.Message)
			}
			if result == nil {
				return nil
			}
			return json.Unmarshal(m.Result, result)
		case <-ctx.Done():
			err = ctx.Err()
		case <-p.done:
			err = errStopped
		}
	}
	p.mu.Lock()
	delete(p.wait, id)
	p.mu.Unlock()
	return err
}
