package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Template7/cli-tool/internal/api"
)

// fileStore keeps the admin session of one backend in a file only the user can
// read: whoever has it is the admin until the session ends.
type fileStore struct{ path string }

// newFileStore returns the store for the backend at endpoint, in the user's
// config directory.
func newFileStore(endpoint string) (fileStore, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return fileStore{}, err
	}
	sum := sha256.Sum256([]byte(strings.TrimRight(endpoint, "/")))
	return fileStore{filepath.Join(dir, "template7-cli", "session-"+hex.EncodeToString(sum[:8])+".json")}, nil
}

func (f fileStore) Load() (api.Session, error) {
	b, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return api.Session{}, api.ErrNotLoggedIn
	}
	if err != nil {
		return api.Session{}, err
	}
	var s api.Session
	if err := json.Unmarshal(b, &s); err != nil || s.RefreshToken == "" {
		return api.Session{}, api.ErrNotLoggedIn // unreadable: a new login replaces it
	}
	return s, nil
}

// Save replaces the file in one step, so another command never reads half of it.
func (f fileStore) Save(s api.Session) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	dir := filepath.Dir(f.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "session-*.tmp") // mode 0600
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // fails once renamed
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), f.path)
}

func (f fileStore) Delete() error {
	if err := os.Remove(f.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
