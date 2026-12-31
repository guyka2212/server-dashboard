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
	"unicode"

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
	// SSHHostKeys are the keys of this machine's own SSH server, by address.
	SSHHostKeys map[string]string `json:"ssh_host_keys"`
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
	if s.data.SSHHostKeys == nil {
		s.data.SSHHostKeys = map[string]string{}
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
	return WriteFile(s.path("settings.json"), b)
}

// WriteFile replaces a file in one go; only the owner can read it.
func WriteFile(name string, b []byte) error {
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

// Account is the user who may sign in to the dashboard. It exists only on this
// server, and only a salted hash of the password is kept.
type Account struct {
	Username string `json:"username"`
	Hash     string `json:"password_hash"`
}

// SetAccount creates or replaces the account.
func (s *Store) SetAccount(username, pw string) error {
	if err := CheckUsername(username); err != nil {
		return err
	}
	if pw == "" {
		return errors.New("the password cannot be empty")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, pw, salt, iterations, 32)
	if err != nil {
		return err
	}
	enc := base64.RawStdEncoding.EncodeToString
	b, err := json.Marshal(Account{username, fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", iterations, enc(salt), enc(key))})
	if err != nil {
		return err
	}
	return WriteFile(s.path("account.json"), b)
}

// CheckUsername reports what is wrong with a username, if anything.
func CheckUsername(name string) error {
	if name == "" || len(name) > 64 || name != strings.TrimSpace(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return errors.New("the username needs 1 to 64 characters and no spaces around it")
	}
	return nil
}

// Account returns the account, empty if there is none yet. It is read from
// disk each time so that "serverdash set-user" works while running.
func (s *Store) Account() (Account, error) {
	var a Account
	b, err := os.ReadFile(s.path("account.json"))
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &a)
	}
	return a, err
}

// Check reports whether username and password are right. It takes equally long
// whichever of them is wrong.
func (a Account) Check(username, pw string) bool {
	f := strings.Split(a.Hash, "$")
	if len(f) != 4 {
		return false
	}
	iter, err1 := strconv.Atoi(f[1])
	salt, err2 := base64.RawStdEncoding.DecodeString(f[2])
	want, err3 := base64.RawStdEncoding.DecodeString(f[3])
	if err1 != nil || err2 != nil || err3 != nil || iter < 1 || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want)&subtle.ConstantTimeCompare([]byte(username), []byte(a.Username)) == 1
}

// RandomPassword returns a new strong password.
func RandomPassword() string { return rand.Text()[:20] }
