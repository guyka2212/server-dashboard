// Builds the website of ServerDash into a folder: go run ./website FOLDER
//
// The website shows the real dashboard with a made-up server. So this copies the
// pages of the program itself, adds demo.js, which answers in place of a server,
// and writes the list of Fast installs.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/guyka2212/server-dashboard/internal/installs"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("Usage: go run ./website FOLDER")
	}
	if err := build(os.Args[1]); err != nil {
		log.Fatal("Error: ", err)
	}
}

func build(out string) error {
	demo := filepath.Join(out, "demo")
	if err := os.CopyFS(out, os.DirFS("website/site")); err != nil {
		return err
	}
	if err := os.CopyFS(demo, os.DirFS("internal/web/static")); err != nil {
		return err
	}

	// The demo runs before the program's own scripts and once more after them.
	index := filepath.Join(demo, "index.html")
	page, err := os.ReadFile(index)
	if err != nil {
		return err
	}
	first, last := []byte(`<script src="vendor/xterm.js" defer></script>`), []byte("</head>")
	if bytes.Count(page, first) != 1 || bytes.Count(page, last) != 1 {
		return errors.New("index.html has changed; the demo cannot be added to it")
	}
	page = bytes.Replace(page, first, append([]byte("<meta name=\"robots\" content=\"noindex\">\n<script src=\"../demo.js\" defer></script>\n"), first...), 1)
	page = bytes.Replace(page, last, append([]byte("<script src=\"../demo-after.js\" defer></script>\n"), last...), 1)
	if err := os.WriteFile(index, page, 0o644); err != nil {
		return err
	}

	tmp, err := os.MkdirTemp("", "serverdash-website")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	m, err := installs.New(tmp, tmp, "127.0.0.1", 8800, nil)
	if err != nil {
		return err
	}
	list, err := json.Marshal(m.Overview().Apps)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "catalog.json"), list, 0o644)
}
