// Package config reads and changes config.conf.
package config

import (
	_ "embed"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

//go:embed template.conf
var template string

// Config is the content of config.conf.
type Config struct {
	TurnOnStart       bool
	Listen            string
	HTTPS             string // auto, true or false
	TLSCert, TLSKey   string
	Title             string
	RefreshSeconds    int
	HistoryMinutes    int
	Hide, Show        []string
	AllowLimits       bool
	Shortcuts         bool
	ShortcutsUser     string
	OwnApps           bool
	FastInstalls      bool
	Browser           bool
	InstallsDir       string
	InstallsPort      int
	GPU               bool
	GPULimitSeconds   int
	SessionHours      int
	MaxLoginAttempts  int
	LoginBlockMinutes int
	Terminal          bool
	SSHPort           int
}

func text(dst *string) func(string) error {
	return func(v string) error { *dst = v; return nil }
}

func number(dst *int, low, high int) func(string) error {
	return func(v string) error {
		n, err := strconv.Atoi(v)
		if err != nil || n < low || n > high {
			return fmt.Errorf("must be a whole number from %d to %d", low, high)
		}
		*dst = n
		return nil
	}
}

// trueFalse also understands the on and off of older versions.
func trueFalse(v string) string {
	switch v = strings.ToLower(v); v {
	case "on", "yes":
		return "true"
	case "off", "no":
		return "false"
	}
	return v
}

func toggle(dst *bool) func(string) error {
	return func(v string) error {
		v = trueFalse(v)
		if v != "true" && v != "false" {
			return errors.New("must be true or false")
		}
		*dst = v == "true"
		return nil
	}
}

func list(dst *[]string) func(string) error {
	return func(v string) error {
		*dst = nil
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s != "" {
				*dst = append(*dst, s)
			}
		}
		return nil
	}
}

func (c *Config) setters() map[string]func(string) error {
	return map[string]func(string) error{
		"listen": func(v string) error {
			_, port, err := net.SplitHostPort(v)
			if n, perr := strconv.Atoi(port); err != nil || perr != nil || n < 1 || n > 65535 {
				return errors.New("must be an address and a port, such as 127.0.0.1:8787")
			}
			c.Listen = v
			return nil
		},
		"https": func(v string) error {
			v = trueFalse(v)
			if v != "auto" && v != "true" && v != "false" {
				return errors.New("must be auto, true or false")
			}
			c.HTTPS = v
			return nil
		},
		"turn_on_start": toggle(&c.TurnOnStart),
		"tls_cert":      text(&c.TLSCert),
		"tls_key":       text(&c.TLSKey),
		"title": func(v string) error {
			c.Title = v
			if v == "" {
				c.Title = "ServerDash"
			}
			return nil
		},
		"refresh_seconds":     number(&c.RefreshSeconds, 1, 60),
		"history_minutes":     number(&c.HistoryMinutes, 1, 60),
		"hide":                list(&c.Hide),
		"show":                list(&c.Show),
		"allow_limits":        toggle(&c.AllowLimits),
		"gpu":                 toggle(&c.GPU),
		"gpu_limit_seconds":   number(&c.GPULimitSeconds, 1, 3600),
		"session_hours":       number(&c.SessionHours, 1, 8760),
		"max_login_attempts":  number(&c.MaxLoginAttempts, 1, 1000),
		"login_block_minutes": number(&c.LoginBlockMinutes, 1, 1440),
		"shortcuts":           toggle(&c.Shortcuts),
		"shortcuts_user": func(v string) error {
			c.ShortcutsUser = v
			return nil
		},
		"own_apps":      toggle(&c.OwnApps),
		"fast_installs": toggle(&c.FastInstalls),
		"browser":       toggle(&c.Browser),
		"installs_dir": func(v string) error {
			if v != "" && !filepath.IsAbs(v) {
				return errors.New("must be a full path")
			}
			c.InstallsDir = v
			return nil
		},
		"installs_port": number(&c.InstallsPort, 1, 65000),
		"terminal":      toggle(&c.Terminal),
		"ssh_port":      number(&c.SSHPort, 1, 65535),
	}
}

// split takes a line apart; key is empty for comments and blank lines.
func split(line string) (key, value string, err error) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", "", nil
	}
	k, v, ok := strings.Cut(line, "=")
	if !ok || strings.TrimSpace(k) == "" {
		return "", "", errors.New(`expected "name = value"`)
	}
	return strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v), nil
}

func (c *Config) read(content string) error {
	set := c.setters()
	seen := map[string]int{}
	// Windows editors may add a byte order mark; line ends are trimmed anyway.
	for i, line := range strings.Split(strings.TrimPrefix(content, "\ufeff"), "\n") {
		key, value, err := split(line)
		if err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
		if key == "" {
			continue
		}
		f := set[key]
		if f == nil {
			return fmt.Errorf("line %d: there is no setting called %q", i+1, key)
		}
		if seen[key] > 0 {
			return fmt.Errorf("line %d: %s is already set in line %d", i+1, key, seen[key])
		}
		seen[key] = i + 1
		if err := f(value); err != nil {
			return fmt.Errorf("line %d: %s %w", i+1, key, err)
		}
	}
	return nil
}

// Parse reads the content of a file.
func Parse(content string) (Config, error) {
	var c Config
	if err := c.read(template); err != nil { // the template holds the defaults
		return c, fmt.Errorf("template: %w", err)
	}
	if err := c.read(content); err != nil {
		return c, err
	}
	return c, c.check()
}

func (c *Config) check() error {
	if (c.TLSCert == "") != (c.TLSKey == "") {
		return errors.New("tls_cert and tls_key belong together")
	}
	return nil
}

// Override changes settings without saving them.
func (c *Config) Override(pairs ...[2]string) error {
	set := c.setters()
	for _, p := range pairs {
		if err := set[p[0]](p[1]); err != nil {
			return fmt.Errorf("%s %w", p[0], err)
		}
	}
	return c.check()
}

// Load reads a file. One that does not exist means defaults.
func Load(name string) (Config, error) {
	b, err := os.ReadFile(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, err
	}
	c, err := Parse(string(b))
	if err != nil {
		return c, fmt.Errorf("%s: %w", name, err)
	}
	return c, nil
}

// Exists reports whether the file is there.
func Exists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

// Create writes the commented default file unless there is one already.
func Create(name string) error {
	if Exists(name) {
		return nil
	}
	return write(name, template)
}

// switches are the settings that were on or off in older versions.
var switches = map[string]bool{"turn_on_start": true, "https": true, "allow_limits": true, "gpu": true, "terminal": true}

// oldComments are lines of the first template that no longer fit.
var oldComments = strings.NewReplacer(
	"# Name at the top of the page. Empty = the name of the server.", "# Name at the top of the page.",
	"# auto = HTTPS if", "# auto  = HTTPS if",
	"# on   = always HTTPS", "# true  = always HTTPS",
	"# off  = always HTTP.", "# false = always HTTP.",
	"#        unless something in front", "#         unless something in front",
	"# off = the page only", "# false = the page only",
	"# off = do not look", "# false = do not look",
	"# off = no SSH", "# false = no SSH")

// Upgrade brings the file of an older version up to date: true and false
// instead of on and off, and the settings that are new. Everything else stays.
func Upgrade(name string) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	old := string(b)
	if _, err := Parse(old); err != nil {
		return nil // the user has to correct it first; Load says where
	}
	content, has := oldComments.Replace(old), map[string]bool{}
	for _, line := range strings.Split(old, "\n") {
		key, value, _ := split(strings.TrimPrefix(line, "\ufeff"))
		has[key] = true
		if key == "title" && value == "" { // was the name of the server
			content = replace(content, key, "ServerDash")
		}
		if switches[key] && value != trueFalse(value) {
			content = replace(content, key, value)
		}
	}
	for _, part := range []struct{ key, from, before string }{
		// Later ones may be placed before earlier ones.
		{"turn_on_start", "# --- Start ---", "# --- Address ---"},
		{"browser", "# --- Browser ---", "# --- Graphics cards ---"},
		{"fast_installs", "# --- Fast installs ---", "# --- Browser ---"},
		{"own_apps", "# --- Your own apps ---", "# --- Fast installs ---"},
		{"shortcuts", "# --- Shortcuts ---", "# --- Your own apps ---"},
	} {
		if has[part.key] {
			continue
		}
		block := template[strings.Index(template, part.from):strings.Index(template, part.before)]
		if part.key == "fast_installs" && (has["installs_dir"] || has["installs_port"]) || part.key == "shortcuts" && has["shortcuts_user"] {
			continue // the user has deleted a line of it
		}
		if strings.Contains(content, "\r\n") {
			block = strings.ReplaceAll(block, "\n", "\r\n")
		}
		if at := strings.Index(content, part.before); at >= 0 {
			content = content[:at] + block + content[at:]
		} else {
			content = strings.TrimRight(content, "\r\n") + "\n\n" + strings.TrimSpace(block) + "\n"
		}
	}
	if content == old {
		return nil
	}
	if _, err := Parse(content); err != nil {
		return err
	}
	return write(name, content)
}

// Set changes one setting and leaves the rest of the file, comments included,
// as it is. Nothing is saved if the result is not valid.
func Set(name string, pairs ...[2]string) error {
	b, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		b, err = []byte(template), nil
	}
	if err != nil {
		return err
	}
	content := string(b)
	for _, p := range pairs {
		if strings.ContainsFunc(p[1], unicode.IsControl) {
			return fmt.Errorf("%s must be a single line", p[0])
		}
		content = replace(content, strings.ToLower(p[0]), strings.TrimSpace(p[1]))
	}
	if _, err := Parse(content); err != nil {
		return err
	}
	return write(name, content)
}

func replace(content, key, value string) string {
	if switches[key] {
		value = trueFalse(value)
	}
	entry := strings.TrimSpace(key + " = " + value)
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if k, _, err := split(strings.TrimPrefix(line, "\ufeff")); err == nil && k == key {
			if strings.HasSuffix(line, "\r") {
				entry += "\r"
			}
			lines[i] = entry
			return strings.Join(lines, "\n")
		}
	}
	return strings.TrimRight(content, "\r\n") + "\n" + entry + "\n"
}

func write(name, content string) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	tmp := name + ".new"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// Secure reports whether to use HTTPS.
func (c Config) Secure() bool {
	if c.HTTPS != "auto" {
		return c.HTTPS == "true"
	}
	host, _, _ := net.SplitHostPort(c.Listen)
	ip := net.ParseIP(host)
	local := host == "localhost" || ip != nil && ip.IsLoopback()
	return !local || c.TLSCert != ""
}
