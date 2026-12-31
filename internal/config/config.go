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
	Listen            string
	HTTPS             string // auto, on or off
	TLSCert, TLSKey   string
	Title             string
	RefreshSeconds    int
	HistoryMinutes    int
	Hide, Show        []string
	AllowLimits       bool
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

func toggle(dst *bool) func(string) error {
	return func(v string) error {
		switch strings.ToLower(v) {
		case "on", "yes", "true":
			*dst = true
		case "off", "no", "false":
			*dst = false
		default:
			return errors.New("must be on or off")
		}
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
			v = strings.ToLower(v)
			if v != "auto" && v != "on" && v != "off" {
				return errors.New("must be auto, on or off")
			}
			c.HTTPS = v
			return nil
		},
		"tls_cert":            text(&c.TLSCert),
		"tls_key":             text(&c.TLSKey),
		"title":               text(&c.Title),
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
		"terminal":            toggle(&c.Terminal),
		"ssh_port":            number(&c.SSHPort, 1, 65535),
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
		return c.HTTPS == "on"
	}
	host, _, _ := net.SplitHostPort(c.Listen)
	ip := net.ParseIP(host)
	local := host == "localhost" || ip != nil && ip.IsLoopback()
	return !local || c.TLSCert != ""
}
