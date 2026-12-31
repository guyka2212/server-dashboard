package browser

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/guyka2212/server-dashboard/internal/installs"
)

const maxTabs = 12

// Update tells the page what has changed. Pictures are sent as Frame.
type Update struct {
	Type    string `json:"type"` // tab, closed, cursor, clipboard, dialog, note or error
	Tab     int    `json:"tab,omitempty"`
	URL     string `json:"url,omitempty"`
	Title   string `json:"title,omitempty"`
	App     string `json:"app,omitempty"`
	Loading bool   `json:"loading,omitempty"`
	Back    bool   `json:"back,omitempty"`
	Forward bool   `json:"forward,omitempty"`
	Active  bool   `json:"active,omitempty"` // show this tab now
	Text    string `json:"text,omitempty"`
	Kind    string `json:"kind,omitempty"` // of a dialog

	// Frame is the number of the tab and of the picture, 4 bytes each, and a JPEG.
	Frame []byte `json:"-"`
}

// Action is something the user does.
type Action struct {
	Do  string `json:"do"`
	Tab int    `json:"tab"`
	URL string `json:"url"`
	App string `json:"app"` // the URL is that of this app

	Type      string  `json:"type"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	DX        float64 `json:"dx"`
	DY        float64 `json:"dy"`
	Button    int     `json:"button"`
	Buttons   int     `json:"buttons"`
	Clicks    int     `json:"clicks"`
	Modifiers int     `json:"mods"`
	Key       string  `json:"key"`
	Code      string  `json:"code"`
	KeyCode   int     `json:"vk"`
	Text      string  `json:"text"`
	Width     int     `json:"w"`
	Height    int     `json:"h"`
	Scale     float64 `json:"scale"`
	Frame     int     `json:"n"`
	OK        bool    `json:"ok"`
}

type tab struct {
	id              int
	target, session string
	app             string
	url, title      string
	loading         bool
	back, forward   int // entries of the history, 0 = none
}

// View is what one page shows: some tabs, one of them visible.
type View struct {
	Out  chan Update
	Done chan struct{} // closed when the view has ended; Err says why
	Err  error

	b    *Browser
	pipe *pipe
	once sync.Once

	mu           sync.Mutex
	tabs         map[int]*tab
	last, active int
	opening      int
	w, h         int
	scale        float64
	mouse        *[2]float64 // where it is, until its pointer was looked up
}

// Open starts the browser if necessary. scale is the pixel density of the screen.
func (b *Browser) Open(ctx context.Context, w, h int, scale float64) (*View, error) {
	v := &View{Out: make(chan Update, 512), Done: make(chan struct{}), b: b, tabs: map[int]*tab{}}
	v.size(w, h, scale)
	b.add(v)
	density := 1
	if v.scale > 1 {
		density = 2
	}
	p, err := b.start(ctx, density)
	if err != nil {
		b.remove(v)
		return nil, err
	}
	b.mu.Lock()
	v.pipe = p
	b.mu.Unlock()
	select {
	case <-p.done:
		v.end(errStopped)
	default:
		go v.watch()
	}
	return v, nil
}

// Close closes the tabs of the view.
func (v *View) Close() { v.end(nil) }

func (v *View) end(err error) {
	v.once.Do(func() {
		v.Err = err
		close(v.Done)
		v.mu.Lock()
		for _, t := range v.tabs {
			v.pipe.send("", "Target.closeTarget", obj{"targetId": t.target})
		}
		v.mu.Unlock()
		v.b.remove(v)
	})
}

func (v *View) say(u Update) {
	select {
	case v.Out <- u:
	case <-v.Done:
	default: // nobody has taken anything for long
		go v.end(errStopped)
	}
}

func (v *View) size(w, h int, scale float64) {
	v.w, v.h, v.scale = min(max(w, 200), 2560), min(max(h, 150), 1600), min(max(scale, 1), 2)
}

func (v *View) metrics(t *tab) {
	v.pipe.send(t.session, "Emulation.setDeviceMetricsOverride", obj{"width": v.w, "height": v.h, "deviceScaleFactor": v.scale, "mobile": false})
}

func (v *View) cast(t *tab) {
	v.pipe.send(t.session, "Page.stopScreencast", nil)
	v.pipe.send(t.session, "Page.startScreencast", obj{"format": "jpeg", "quality": 82, "maxWidth": int(float64(v.w) * v.scale), "maxHeight": int(float64(v.h) * v.scale)})
}

func (t *tab) update(active bool) Update {
	return Update{Type: "tab", Tab: t.id, URL: t.url, Title: t.title, App: t.app, Loading: t.loading, Back: t.back > 0, Forward: t.forward > 0, Active: active}
}

// show makes a tab the visible one. mu is held.
func (v *View) show(t *tab) {
	if old := v.tabs[v.active]; old != nil && old != t {
		v.pipe.send(old.session, "Page.stopScreencast", nil)
	}
	v.active = t.id
	v.metrics(t)
	v.pipe.send(t.session, "Page.bringToFront", nil)
	v.cast(t)
	v.say(t.update(true))
}

// adopt starts to control a page and shows it as a new tab.
func (v *View) adopt(ctx context.Context, target, app string) (*tab, error) {
	var at struct{ SessionID string }
	if err := v.pipe.call(ctx, "", "Target.attachToTarget", obj{"targetId": target, "flatten": true}, &at); err != nil {
		return nil, err
	}
	s := at.SessionID
	v.mu.Lock()
	v.last++
	t := &tab{id: v.last, target: target, session: s, app: app}
	v.tabs[t.id] = t
	v.metrics(t)
	v.mu.Unlock()
	for _, c := range []struct {
		method string
		params obj
	}{
		{"Page.enable", nil},
		{"Page.addScriptToEvaluateOnNewDocument", obj{"source": pageScript, "worldName": "serverdash", "runImmediately": true}},
		{"Page.setInterceptFileChooserDialog", obj{"enabled": true}},
		{"Emulation.setFocusEmulationEnabled", obj{"enabled": true}},
		{"Emulation.setEmulatedMedia", obj{"features": []obj{{"name": "prefers-color-scheme", "value": "dark"}}}},
	} {
		if err := v.pipe.call(ctx, s, c.method, c.params, nil); err != nil {
			return nil, err
		}
	}
	v.mu.Lock()
	v.show(t)
	v.mu.Unlock()
	select {
	case <-v.Done: // closed in the meantime
		v.pipe.send("", "Target.closeTarget", obj{"targetId": target})
	default:
	}
	return t, nil
}

func (v *View) open(address, app string) {
	v.mu.Lock()
	full := len(v.tabs)+v.opening >= maxTabs
	if !full {
		v.opening++
	}
	v.mu.Unlock()
	if full {
		v.say(Update{Type: "note", Text: "Close a tab first. No more can be open."})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var made struct{ TargetID string }
	err := v.pipe.call(ctx, "", "Target.createTarget", obj{"url": "about:blank"}, &made)
	var t *tab
	if err == nil {
		t, err = v.adopt(ctx, made.TargetID, app)
	}
	v.mu.Lock()
	v.opening--
	v.mu.Unlock()
	if err != nil {
		v.say(Update{Type: "error", Text: "The page could not be opened: " + err.Error()})
		return
	}
	v.pipe.send(t.session, "Page.navigate", obj{"url": address})
}

var schemeRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:(//|[^0-9])`)
var portRe = regexp.MustCompile(`^:?([0-9]{1,5})(/.*)?$`)

// Address turns what somebody types into an address. Files of the browser and
// its own pages cannot be opened.
func Address(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return "", installs.InputError("Type an address, such as localhost:3000")
	}
	if m := portRe.FindStringSubmatch(s); m != nil {
		s = "localhost:" + m[1] + m[2]
	}
	if !schemeRe.MatchString(s) {
		host, _, _ := strings.Cut(s, "/")
		name := host
		if i := strings.LastIndexByte(host, ':'); i >= 0 && !strings.HasSuffix(host, "]") {
			name = host[:i]
		}
		// Programs on servers and in home networks mostly have no HTTPS.
		if name == host && strings.Contains(name, ".") && !numeric.MatchString(name) && !strings.HasSuffix(name, ".localhost") && !strings.HasSuffix(name, ".local") {
			s = "https://" + s
		} else {
			s = "http://" + s
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return "", installs.InputError("Only addresses with http:// and https:// can be opened.")
	}
	return u.String(), nil
}

var numeric = regexp.MustCompile(`^[0-9.]+$|^\[`)

// Do carries out an action. Those of one view have to come one after another.
func (v *View) Do(a Action) {
	v.mu.Lock()
	defer v.mu.Unlock()
	t := v.tabs[a.Tab]
	send := func(method string, params obj) { v.pipe.send(t.session, method, params) }
	switch {
	case a.Do == "new":
		go v.open(a.URL, a.App)
		return
	case a.Do == "size":
		v.size(a.Width, a.Height, a.Scale)
		if t := v.tabs[v.active]; t != nil {
			v.metrics(t)
			v.cast(t)
		}
		return
	case a.Do == "hide": // no tab is visible
		if t := v.tabs[v.active]; t != nil {
			v.pipe.send(t.session, "Page.stopScreencast", nil)
		}
		v.active = 0
		return
	case t == nil:
		return
	}
	switch a.Do {
	case "show":
		v.show(t)
	case "close":
		v.pipe.send("", "Target.closeTarget", obj{"targetId": t.target})
	case "go":
		t.app = a.App
		send("Page.navigate", obj{"url": a.URL})
	case "back":
		if t.back > 0 {
			send("Page.navigateToHistoryEntry", obj{"entryId": t.back})
		}
	case "forward":
		if t.forward > 0 {
			send("Page.navigateToHistoryEntry", obj{"entryId": t.forward})
		}
	case "reload":
		send("Page.reload", nil)
	case "stop":
		send("Page.stopLoading", nil)
	case "ack":
		send("Page.screencastFrameAck", obj{"sessionId": a.Frame})
	case "mouse":
		kind := map[string]string{"down": "mousePressed", "up": "mouseReleased", "move": "mouseMoved"}[a.Type]
		button := map[int]string{0: "left", 1: "middle", 2: "right", 3: "back", 4: "forward"}[a.Button]
		if kind == "" || button == "" {
			button = "none"
		}
		if kind == "" {
			return
		}
		send("Input.dispatchMouseEvent", obj{"type": kind, "x": a.X, "y": a.Y, "button": button, "buttons": a.Buttons, "clickCount": a.Clicks, "modifiers": a.Modifiers})
		if a.Type == "move" && a.Buttons == 0 {
			if v.mouse == nil {
				time.AfterFunc(80*time.Millisecond, func() { v.cursor(t.session) })
			}
			v.mouse = &[2]float64{a.X, a.Y}
		}
	case "wheel":
		send("Input.dispatchMouseEvent", obj{"type": "mouseWheel", "x": a.X, "y": a.Y, "deltaX": a.DX, "deltaY": a.DY, "modifiers": a.Modifiers})
	case "key":
		kind := "keyUp"
		if a.Type == "down" {
			kind = "rawKeyDown"
			if a.Text != "" {
				kind = "keyDown"
			}
		}
		send("Input.dispatchKeyEvent", obj{"type": kind, "key": a.Key, "code": a.Code, "windowsVirtualKeyCode": a.KeyCode, "text": a.Text, "modifiers": a.Modifiers})
	case "text":
		send("Input.insertText", obj{"text": a.Text})
	case "copy":
		go v.copy(t.session)
	case "dialog":
		send("Page.handleJavaScriptDialog", obj{"accept": a.OK, "promptText": a.Text})
	}
}

func (v *View) evaluate(session, expression string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var r struct{ Result struct{ Value any } }
	v.pipe.call(ctx, session, "Runtime.evaluate", obj{"expression": expression, "returnByValue": true}, &r)
	s, _ := r.Result.Value.(string)
	return s
}

// cursor tells which mouse pointer the page wants, because the picture has none.
func (v *View) cursor(session string) {
	v.mu.Lock()
	at, _ := json.Marshal(v.mouse)
	v.mouse = nil
	v.mu.Unlock()
	c := v.evaluate(session, `(() => { const e = document.elementFromPoint(...`+string(at)+`); if (!e) return "default"; const c = getComputedStyle(e).cursor;
		return c !== "auto" ? c : e.matches("textarea,[contenteditable],input:not([type=button],[type=submit],[type=reset],[type=checkbox],[type=radio],[type=range],[type=color],[type=file])") ? "text" : "default"; })()`)
	if cursorRe.MatchString(c) {
		v.say(Update{Type: "cursor", Text: c})
	}
}

var cursorRe = regexp.MustCompile(`^[a-z-]{1,20}$`)

func (v *View) copy(session string) {
	text := v.evaluate(session, `(() => { const e = document.activeElement; let s = ""; try { if (e && e.type !== "password" && typeof e.selectionStart === "number") s = e.value.slice(e.selectionStart, e.selectionEnd); } catch {} return s || String(getSelection()); })()`)
	v.say(Update{Type: "clipboard", Text: text}) // even if empty; the page waits for it when cutting
}

// look asks for the address, the title and the history of a tab.
func (v *View) look(t *tab) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var h struct {
		CurrentIndex int
		Entries      []struct {
			ID         int
			URL, Title string
		}
	}
	if v.pipe.call(ctx, t.session, "Page.getNavigationHistory", nil, &h) != nil || h.CurrentIndex < 0 || h.CurrentIndex >= len(h.Entries) {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	e, before := h.Entries[h.CurrentIndex], *t
	t.url, t.title, t.back, t.forward = e.URL, e.Title, 0, 0
	if t.url == "about:blank" {
		t.url = ""
	}
	// Every tab starts empty; nobody wants to go back there.
	if i := h.CurrentIndex - 1; i >= 0 && h.Entries[i].URL != "about:blank" {
		t.back = h.Entries[i].ID
	}
	if i := h.CurrentIndex + 1; i < len(h.Entries) {
		t.forward = h.Entries[i].ID
	}
	if *t != before {
		v.say(t.update(false))
	}
}

// watch notices what pages change with scripts, such as their title.
func (v *View) watch() {
	c := time.NewTicker(time.Second)
	defer c.Stop()
	for {
		select {
		case <-v.Done:
			return
		case <-c.C:
			v.mu.Lock()
			t := v.tabs[v.active]
			v.mu.Unlock()
			if t != nil {
				v.look(t)
			}
		}
	}
}

// find returns the tab with a session or a target.
func (b *Browser) find(p *pipe, session, target string) (*View, *tab) {
	b.mu.Lock()
	var all []*View
	for v := range b.views {
		if v.pipe == p {
			all = append(all, v)
		}
	}
	b.mu.Unlock()
	for _, v := range all {
		v.mu.Lock()
		for _, t := range v.tabs {
			if session != "" && t.session == session || target != "" && t.target == target {
				v.mu.Unlock()
				return v, t
			}
		}
		v.mu.Unlock()
	}
	return nil, nil
}

// event handles what Chromium reports.
func (b *Browser) event(p *pipe, m message) {
	switch m.Method {
	case "Page.screencastFrame", "Page.frameNavigated", "Page.navigatedWithinDocument", "Page.frameStartedLoading", "Page.frameStoppedLoading",
		"Page.javascriptDialogOpening", "Page.fileChooserOpened", "Target.targetCreated", "Target.targetDestroyed", "Target.targetInfoChanged", "Target.targetCrashed", "Browser.downloadWillBegin":
	default:
		return
	}
	var e struct {
		Data       string
		SessionID  int
		FrameID    string
		Frame      struct{ ParentID string }
		Type       string
		Message    string
		TargetID   string
		TargetInfo struct{ TargetID, Type, OpenerID string }
	}
	if m.Method == "Page.screencastFrame" {
		v, t := b.find(p, m.Session, "")
		if v == nil || json.Unmarshal(m.Params, &e) != nil {
			return
		}
		picture, err := base64.StdEncoding.DecodeString(e.Data)
		if err != nil {
			return
		}
		f := binary.BigEndian.AppendUint32(make([]byte, 0, 8+len(picture)), uint32(t.id))
		v.say(Update{Frame: append(binary.BigEndian.AppendUint32(f, uint32(e.SessionID)), picture...)})
		return
	}
	json.Unmarshal(m.Params, &e)
	if m.Method == "Target.targetCreated" {
		// A page has opened another one.
		if e.TargetInfo.Type != "page" || e.TargetInfo.OpenerID == "" {
			return
		}
		if v, t := b.find(p, "", e.TargetInfo.OpenerID); v != nil {
			go v.popup(e.TargetInfo.TargetID, t.app)
		}
		return
	}
	target := e.TargetID
	if target == "" {
		target = e.TargetInfo.TargetID
	}
	if m.Method == "Browser.downloadWillBegin" {
		target = e.FrameID // the same as the target, unless it is a frame in the page
	}
	v, t := b.find(p, m.Session, target)
	if v == nil {
		return
	}
	switch m.Method {
	case "Page.frameNavigated":
		if e.Frame.ParentID == "" {
			go v.look(t)
		}
	case "Page.navigatedWithinDocument", "Target.targetInfoChanged":
		go v.look(t)
	case "Page.frameStartedLoading", "Page.frameStoppedLoading":
		if e.FrameID == t.target {
			v.mu.Lock()
			t.loading = m.Method == "Page.frameStartedLoading"
			v.say(t.update(false))
			v.mu.Unlock()
			go v.look(t)
		}
	case "Page.javascriptDialogOpening":
		if e.Type == "beforeunload" {
			p.send(m.Session, "Page.handleJavaScriptDialog", obj{"accept": true})
			return
		}
		v.say(Update{Type: "dialog", Tab: t.id, Kind: e.Type, Text: e.Message})
	case "Page.fileChooserOpened":
		v.say(Update{Type: "note", Tab: t.id, Text: "Files cannot be chosen here."})
	case "Browser.downloadWillBegin":
		v.say(Update{Type: "note", Tab: t.id, Text: "Files cannot be downloaded here."})
	case "Target.targetCrashed":
		v.say(Update{Type: "note", Tab: t.id, Text: "This page has crashed. Load it again."})
	case "Target.targetDestroyed":
		v.mu.Lock()
		delete(v.tabs, t.id)
		if v.active == t.id {
			v.active = 0
		}
		v.mu.Unlock()
		v.say(Update{Type: "closed", Tab: t.id})
	}
}

func (v *View) popup(target, app string) {
	v.mu.Lock()
	full := len(v.tabs)+v.opening >= maxTabs
	v.mu.Unlock()
	if full {
		v.pipe.send("", "Target.closeTarget", obj{"targetId": target})
		v.say(Update{Type: "note", Text: "Close a tab first. No more can be open."})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if t, err := v.adopt(ctx, target, app); err == nil {
		v.look(t)
	}
}
