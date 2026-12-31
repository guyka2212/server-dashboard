// Package store keeps settings on disk.
package store

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/guyka2212/server-dashboard/internal/model"
)

// Saved is a limit plus what is needed to find the app again.
type Saved struct {
	Name    string      `json:"name"`
	Kind    string      `json:"kind"`
	Target  string      `json:"target,omitempty"`
	Runtime string      `json:"runtime,omitempty"`
	Limit   model.Limit `json:"limit"`
}

// Data is the content of settings.json.
type Data struct {
	Limits     map[string]Saved   `json:"limits"`
	Visibility map[string]bool    `json:"visibility"` // app ID -> is mine
	GPUPower   map[string]float64 `json:"gpu_power"`  // GPU ID -> watts
}

// Store is safe for concurrent use.
type Store struct {
	dir  string
	mu   sync.Mutex
	data Data
}

// Open reads the settings in dir, creating it if needed.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := protect(dir); err != nil {
		return nil, fmt.Errorf("protect %s: %w", dir, err)
	}
	s := &Store{dir: dir}
	b, err := os.ReadFile(s.path("settings.json"))
	if err == nil {
		if err := json.Unmarshal(b, &s.data); err != nil {
			return nil, fmt.Errorf("settings.json is damaged: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.data.Limits == nil {
		s.data.Limits = map[string]Saved{}
	}
	if s.data.Visibility == nil {
		s.data.Visibility = map[string]bool{}
	}
	if s.data.GPUPower == nil {
		s.data.GPUPower = map[string]float64{}
	}
	return s, nil
}

func (s *Store) path(name string) string { return filepath.Join(s.dir, name) }

// Dir is the data directory.
func (s *Store) Dir() string { return s.dir }

// View calls f with the settings; f must not keep or change them.
func (s *Store) View(f func(*Data)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.data)
}

// Update changes the settings and saves them.
func (s *Store) Update(f func(*Data)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.data)
	b, err := json.MarshalIndent(&s.data, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(s.path("settings.json"), b)
}

func writeFile(name string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".tmp-*") // created with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}

const iterations = 600_000

// SetPassword stores a salted hash of the password.
func (s *Store) SetPassword(pw string) error {
	if len(pw) < 10 {
		return errors.New("the password needs at least 10 characters")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, pw, salt, iterations, 32)
	if err != nil {
		return err
	}
	enc := base64.RawStdEncoding.EncodeToString
	return writeFile(s.path("password"), fmt.Appendf(nil, "pbkdf2-sha256$%d$%s$%s\n", iterations, enc(salt), enc(key)))
}

// PasswordHash returns the stored hash, or "" if there is none. It is read
// from disk each time so that "serverdash set-password" works while running.
func (s *Store) PasswordHash() (string, error) {
	b, err := os.ReadFile(s.path("password"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(b)), err
}

// CheckPassword reports whether pw is right.
func (s *Store) CheckPassword(pw string) bool {
	h, err := s.PasswordHash()
	f := strings.Split(h, "$")
	if err != nil || len(f) != 4 {
		return false
	}
	iter, err1 := strconv.Atoi(f[1])
	salt, err2 := base64.RawStdEncoding.DecodeString(f[2])
	want, err3 := base64.RawStdEncoding.DecodeString(f[3])
	if err1 != nil || err2 != nil || err3 != nil || iter < 1 || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// GeneratePassword creates and stores a random password if none is set.
func (s *Store) GeneratePassword() (string, error) {
	if h, err := s.PasswordHash(); err != nil || h != "" {
		return "", err
	}
	pw := rand.Text()[:20]
	return pw, s.SetPassword(pw)
}
