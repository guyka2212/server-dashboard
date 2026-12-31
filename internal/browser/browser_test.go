package browser

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		"3000": "http://localhost:3000", ":3000/x?y=1": "http://localhost:3000/x?y=1", "localhost:3000": "http://localhost:3000", " localhost ": "http://localhost",
		"192.168.1.5": "http://192.168.1.5", "192.168.1.5:80/a": "http://192.168.1.5:80/a", "jellyfin.localhost:8096": "http://jellyfin.localhost:8096", "nas.local": "http://nas.local",
		"example.com": "https://example.com", "example.com/a:b": "https://example.com/a:b", "example.com:8080": "http://example.com:8080", "http://example.com": "http://example.com", "HTTPS://example.com/": "https://example.com/", "[::1]:80": "http://[::1]:80",
	} {
		if got, err := Address(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "two words", "file:///etc/passwd", "javascript:alert(1)", "chrome://version", "about:blank", "data:text/html,x", "view-source:http://x", "http://"} {
		if got, err := Address(in); err == nil {
			t.Errorf("%q was accepted as %q", in, got)
		}
	}
}

// TestBrowser needs SERVERDASH_TEST_BROWSER: the path of a Chromium, or
// "docker" to install and use the real thing.
func TestBrowser(t *testing.T) {
	program := os.Getenv("SERVERDASH_TEST_BROWSER")
	if program == "" {
		t.Skip("SERVERDASH_TEST_BROWSER is not set")
	}
	b := &Browser{views: map[*View]bool{}}
	if program != "docker" {
		b.Program, b.Dir = program, t.TempDir()
	} else if b.check(); !b.ready {
		if err := b.Install(); err != nil {
			t.Fatal(err)
		}
		for start := time.Now(); ; time.Sleep(time.Second) {
			s := b.Status()
			if s.Error != "" || time.Since(start) > 10*time.Minute {
				t.Fatalf("%+v", s)
			}
			if s.Ready && s.Step == "" {
				t.Log("installed in", time.Since(start).Round(time.Second))
				break
			}
		}
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			w.Header().Set("Content-Disposition", "attachment; filename=x.bin")
			w.Write([]byte("x"))
			return
		}
		fmt.Fprintf(w, `<!DOCTYPE html><title>Page %s</title><body style="margin:0;height:3000px;background:#0a0">
			<input id=i style="position:absolute;left:0;top:0;width:200px;height:40px" oninput="document.title='typed '+value" onkeydown="if(event.key=='Enter')document.title='enter '+value">
			<select id=s style="position:absolute;left:0;top:50px;width:200px;height:30px" onchange="document.title='chose '+value"><option>one<option>two<option>three</select>
			<a style="position:absolute;left:300px;top:0;width:100px;height:40px" href="/next">next</a>
			<a style="position:absolute;left:300px;top:50px;width:100px;height:40px" target=_blank href="/popup">popup</a>
			<a style="position:absolute;left:300px;top:100px;width:100px;height:40px" href="/file">file</a>
			<button style="position:absolute;left:300px;top:150px;width:100px;height:40px" onclick="document.title='answer '+prompt('name?')">ask</button>
			<input type=file style="position:absolute;left:0;top:150px;width:200px;height:40px">
			<script>onscroll=()=>document.title='scrolled'</script>`, r.URL.Path)
	}))
	defer site.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	v, err := b.Open(ctx, 800, 600, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
	frames, picture := 0, []byte(nil)
	until := func(what string, ok func(Update) bool) Update {
		t.Helper()
		late := time.After(15 * time.Second)
		var seen []string
		for {
			select {
			case u := <-v.Out:
				if u.Frame != nil {
					frames++
					picture = u.Frame[8:]
					v.Do(Action{Do: "ack", Tab: int(u.Frame[3]), Frame: int(u.Frame[6])<<8 | int(u.Frame[7])})
				} else {
					seen = append(seen, fmt.Sprintf("%+v", u))
				}
				if ok(u) {
					return u
				}
			case <-v.Done:
				t.Fatalf("%s: ended: %v", what, v.Err)
			case <-late:
				t.Fatalf("%s did not happen, but:\n%s", what, strings.Join(seen, "\n"))
			}
		}
	}
	title := func(want string) Update {
		t.Helper()
		return until(want, func(u Update) bool { return u.Type == "tab" && u.Title == want })
	}
	n := 0
	click := func(x, y float64) {
		for _, kind := range []string{"move", "down", "up"} {
			v.Do(Action{Do: "mouse", Tab: n, Type: kind, X: x, Y: y, Clicks: 1, Buttons: map[string]int{"down": 1}[kind]})
		}
	}

	v.Do(Action{Do: "new", URL: site.URL + "/start", App: "test"})
	n = title("Page /start").Tab
	green := func() bool {
		if picture == nil {
			return false
		}
		img, err := jpeg.Decode(bytes.NewReader(picture))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != 1600 || img.Bounds().Dy() != 1200 {
			t.Fatal("size of the picture:", img.Bounds())
		}
		r, g, _, _ := img.At(1400, 1000).RGBA()
		return g>>8 > 120 && r>>8 < 60
	}
	if !green() { // it may have come before the title
		until("the page in the picture", func(Update) bool { return green() })
	}

	click(20, 20)
	v.Do(Action{Do: "key", Tab: n, Type: "down", Key: "h", Code: "KeyH", KeyCode: 72, Text: "h"})
	title("typed h")
	v.Do(Action{Do: "text", Tab: n, Text: "é שלום"})
	title("typed hé שלום")
	v.Do(Action{Do: "key", Tab: n, Type: "down", Key: "a", Code: "KeyA", KeyCode: 65, Modifiers: 2})
	time.Sleep(200 * time.Millisecond)
	v.Do(Action{Do: "copy", Tab: n})
	if u := until("the copy", func(u Update) bool { return u.Type == "clipboard" }); u.Text != "hé שלום" {
		t.Errorf("copied %q", u.Text)
	}
	v.Do(Action{Do: "key", Tab: n, Type: "down", Key: "Enter", Code: "Enter", KeyCode: 13, Text: "\r"})
	title("enter hé שלום")

	click(50, 65) // opens the list that Chromium itself does not show
	time.Sleep(200 * time.Millisecond)
	click(50, 125)
	title("chose two")

	click(320, 170)
	until("the question", func(u Update) bool { return u.Type == "dialog" && u.Kind == "prompt" && u.Text == "name?" })
	v.Do(Action{Do: "dialog", Tab: n, OK: true, Text: "Anna"})
	title("answer Anna")

	click(320, 120)
	until("the download note", func(u Update) bool { return u.Type == "note" && strings.Contains(u.Text, "downloaded") })
	click(20, 170)
	until("the upload note", func(u Update) bool { return u.Type == "note" && strings.Contains(u.Text, "chosen") })

	v.Do(Action{Do: "mouse", Tab: n, Type: "move", X: 320, Y: 20, Button: -1})
	until("the pointer", func(u Update) bool { return u.Type == "cursor" && u.Text == "pointer" })
	v.Do(Action{Do: "wheel", Tab: n, X: 500, Y: 300, DY: 400})
	title("scrolled")
	v.Do(Action{Do: "wheel", Tab: n, X: 500, Y: 300, DY: -4000})
	time.Sleep(300 * time.Millisecond)

	click(320, 20)
	until("the next page", func(u Update) bool { return u.Type == "tab" && u.Title == "Page /next" && u.Back })
	v.Do(Action{Do: "back", Tab: n})
	until("the way back", func(u Update) bool {
		return u.Type == "tab" && strings.HasSuffix(u.URL, "/start") && u.Forward && !u.Back
	})
	v.Do(Action{Do: "forward", Tab: n})
	until("the way forward", func(u Update) bool { return u.Type == "tab" && strings.HasSuffix(u.URL, "/next") && u.Back })
	v.Do(Action{Do: "size", Width: 640, Height: 480, Scale: 1})
	until("a smaller picture", func(u Update) bool {
		if u.Frame == nil {
			return false
		}
		c, err := jpeg.DecodeConfig(bytes.NewReader(picture))
		return err == nil && c.Width == 640 && c.Height == 480
	})

	click(320, 70)
	shown := false
	p := until("the other tab", func(u Update) bool {
		if u.Type != "tab" || u.Tab == n {
			return false
		}
		shown = shown || u.Active
		return shown && u.Title == "Page /popup"
	})
	if p.App != "test" {
		t.Errorf("%+v", p)
	}
	v.Do(Action{Do: "close", Tab: p.Tab})
	until("the closed tab", func(u Update) bool { return u.Type == "closed" && u.Tab == p.Tab })
	v.Do(Action{Do: "show", Tab: n})
	until("the first tab again", func(u Update) bool { return u.Frame != nil && int(u.Frame[3]) == n })

	b.Stop()
	select {
	case <-v.Done:
		if v.Err != errStopped {
			t.Error(v.Err)
		}
	case <-time.After(15 * time.Second):
		t.Error("the view did not end with the browser")
	}
	// It starts again when it is needed.
	v, err = b.Open(ctx, 800, 600, 1)
	if err != nil {
		t.Fatal(err)
	}
	v.Do(Action{Do: "new", URL: site.URL + "/again"})
	title("Page /again")
	v.Close()
	b.Stop()
}
