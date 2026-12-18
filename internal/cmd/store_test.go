package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Template7/cli-tool/internal/api"
)

func TestFileStore(t *testing.T) {
	f := fileStore{filepath.Join(t.TempDir(), "template7-cli", "s.json")}
	if _, err := f.Load(); !errors.Is(err, api.ErrNotLoggedIn) {
		t.Fatalf("empty: %v", err)
	}
	for _, token := range []string{"r1", "r2"} { // the second replaces the first
		if err := f.Save(api.Session{RefreshToken: token}); err != nil {
			t.Fatal(err)
		}
		if s, err := f.Load(); err != nil || s.RefreshToken != token {
			t.Fatalf("%+v, %v", s, err)
		}
	}
	if fi, err := os.Stat(f.path); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, %v", fi.Mode(), err)
	}
	if left, _ := os.ReadDir(filepath.Dir(f.path)); len(left) != 1 {
		t.Fatalf("files left: %v", left)
	}
	for range 2 { // deleting twice is fine
		if err := f.Delete(); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(f.path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Load(); !errors.Is(err, api.ErrNotLoggedIn) {
		t.Fatalf("broken file: %v", err)
	}
}

func TestFileStore_OnePerBackend(t *testing.T) {
	a, err := newFileStore("http://localhost:31080/")
	if err != nil {
		t.Skip(err) // no home directory
	}
	same, _ := newFileStore("http://localhost:31080")
	other, _ := newFileStore("https://api.example.com")
	if a != same || a == other {
		t.Fatal(a, same, other)
	}
}
