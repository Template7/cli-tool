package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"
)

type memStore struct{ s *Session }

func (m *memStore) Load() (Session, error) {
	if m.s == nil {
		return Session{}, ErrNotLoggedIn
	}
	return *m.s, nil
}
func (m *memStore) Save(s Session) error { m.s = &s; return nil }
func (m *memStore) Delete() error        { m.s = nil; return nil }

func TestLoginWithGoogle(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			ok(w, map[string]any{"clientId": "cid"})
			return
		}
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		if r.URL.Path != "/api/v1/login/google" || b["idToken"] != "jwt" {
			t.Errorf("%s %v", r.URL.Path, b)
		}
		ok(w, tokens{AccessToken: "a1", ExpiresIn: 600, RefreshToken: "r1"})
	})
	if id, err := c.GoogleClientId(context.Background()); id != "cid" || err != nil {
		t.Fatal(id, err)
	}
	s, err := c.LoginWithGoogle(context.Background(), "jwt")
	if err != nil || s.AccessToken != "a1" || s.RefreshToken != "r1" || !s.fresh() {
		t.Fatalf("session %+v, err %v", s, err)
	}
}

func TestAdmin_RefreshesAndSaves(t *testing.T) {
	refreshes := 0
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/login/refresh" {
			refreshes++
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["refreshToken"] != "r1" {
				t.Errorf("refreshed with %q", b["refreshToken"])
			}
			ok(w, tokens{AccessToken: "a2", ExpiresIn: 600, RefreshToken: "r2"})
			return
		}
		if a := r.Header.Get("Authorization"); a != "Bearer a2" && a != "Bearer a3" {
			t.Errorf("authorization %q", a)
		}
		ok(w, map[string]any{})
	})
	store := &memStore{&Session{AccessToken: "a1", RefreshToken: "r1", Expires: time.Now()}}
	admin, err := c.Admin(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Me(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.s.RefreshToken != "r2" || refreshes != 1 {
		t.Fatalf("stored %+v after %d refreshes", store.s, refreshes)
	}
	// refreshed by another process: its token is used, not ours
	store.s = &Session{AccessToken: "a3", RefreshToken: "r3", Expires: time.Now().Add(time.Hour)}
	if _, err := admin.Me(context.Background()); err != nil || refreshes != 1 {
		t.Fatal(err, refreshes)
	}
}

func TestAdmin_SessionOver(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, _ *http.Request) {
		fail(w, http.StatusUnauthorized, CodeInvalidRefreshToken, "invalid or expired refresh token")
	})
	store := &memStore{&Session{RefreshToken: "r1"}}
	if _, err := c.Admin(context.Background(), store); !errors.Is(err, ErrNotLoggedIn) || store.s != nil {
		t.Fatalf("err %v, stored %v", err, store.s)
	}
	if _, err := c.Admin(context.Background(), store); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatal(err)
	}
}

func TestAdmin_KeepsTheSessionWhenTheBackendFails(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, _ *http.Request) { fail(w, http.StatusInternalServerError, 1037, "redis") })
	store := &memStore{&Session{RefreshToken: "r1"}}
	if _, err := c.Admin(context.Background(), store); err == nil || store.s == nil {
		t.Fatalf("err %v, stored %v", err, store.s)
	}
}

func TestLogout(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		kept   bool
	}{
		"ended":         {http.StatusOK, false},
		"already ended": {http.StatusUnauthorized, false},
		"backend fails": {http.StatusInternalServerError, true},
	} {
		t.Run(name, func(t *testing.T) {
			cl := newClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/logout" || r.Header.Get("Authorization") != "Bearer a1" {
					t.Errorf("%s %v", r.URL.Path, r.Header)
				}
				if c.status == http.StatusOK {
					ok(w, nil)
				} else {
					fail(w, c.status, 1, "x")
				}
			})
			store := &memStore{&Session{AccessToken: "a1", RefreshToken: "r1", Expires: time.Now().Add(time.Hour)}}
			err := cl.Logout(context.Background(), store)
			if (err != nil) != c.kept || (store.s != nil) != c.kept {
				t.Fatalf("err %v, stored %v", err, store.s)
			}
		})
	}
}
