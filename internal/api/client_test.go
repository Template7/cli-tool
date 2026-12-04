package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Template7/common/logger"
)

func ok(w http.ResponseWriter, data any) {
	_ = json.NewEncoder(w).Encode(map[string]any{"requestId": "r", "code": codeOk, "message": "ok", "data": data})
}

func fail(w http.ResponseWriter, status, code int, msg string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"requestId": "r", "code": code, "message": msg})
}

func newClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return New(s.URL+"/", logger.New("error", "console", "test"))
}

func login(w http.ResponseWriter, r *http.Request, expiresIn int, logins *atomic.Int32) bool {
	if r.URL.Path != "/api/v1/login/native" {
		return false
	}
	n := logins.Add(1)
	ok(w, map[string]any{"accessToken": "token-" + string(rune('0'+n)), "expiresIn": expiresIn})
	return true
}

func TestErrorResponse(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		fail(w, http.StatusConflict, CodeUserAlreadyExist, "user already exist")
	})

	_, _, err := c.CreateUser(context.Background(), CreateUser{Username: "abc", Password: "password1"})
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusConflict || e.Message != "user already exist" {
		t.Fatalf("err = %v", err)
	}
	if !HasCode(err, CodeUserAlreadyExist) || HasCode(err, CodeWalletNotEmpty) {
		t.Fatal("HasCode is wrong")
	}
}

func TestNotABackendResponse(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad gateway", http.StatusBadGateway)
	})
	if _, err := c.Me(context.Background()); err == nil || HasCode(err, 0) {
		t.Fatalf("err = %v", err)
	}
}

func TestRateLimit_WaitsAndKeepsTheIdempotencyKey(t *testing.T) {
	var calls atomic.Int32
	keys := map[string]bool{}
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		keys[r.Header.Get(headerIdempotencyKey)] = true
		if calls.Add(1) < 3 {
			w.Header().Set("Retry-After", "0") // means 1s
			fail(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many requests")
			return
		}
		ok(w, nil)
	})

	if err := c.Deposit(context.Background(), "w1", Money{Currency: "usd", Amount: "1"}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("%d calls, want 3", calls.Load())
	}
	if len(keys) != 1 || keys[""] {
		t.Fatalf("idempotency keys across retries: %v, want one", keys)
	}
}

func TestRateLimit_GivesUpWhenTheContextEnds(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "60")
		fail(w, http.StatusTooManyRequests, CodeTooManyRequests, "too many requests")
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Transfer(ctx, "a", "b", Money{Currency: "usd", Amount: "1"}); err == nil {
		t.Fatal("no error")
	}
}

func TestLogin_SendsTheTokenAndLogsInAgainBeforeExpiry(t *testing.T) {
	var logins atomic.Int32
	var tokens []string
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if login(w, r, 10, &logins) { // expires within reLoginIn
			return
		}
		tokens = append(tokens, r.Header.Get("Authorization"))
		ok(w, map[string]any{"userId": "u1"})
	})

	u, err := c.Login(context.Background(), "alice", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if u.Username() != "alice" || c.Username() != "" {
		t.Fatal("Login changed the anonymous client")
	}
	if _, err := u.Me(context.Background()); err != nil {
		t.Fatal(err)
	}
	if logins.Load() != 2 || tokens[0] != "Bearer token-2" {
		t.Fatalf("logins %d, tokens %v", logins.Load(), tokens)
	}
}

func TestLogin_KeepsAFreshToken(t *testing.T) {
	var logins atomic.Int32
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if login(w, r, 600, &logins) {
			return
		}
		ok(w, []Wallet{{Id: "w1", Balances: []Balance{{Currency: "usd", Amount: "1.5"}}}})
	})
	u, err := c.Login(context.Background(), "alice", "password1")
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		ws, err := u.MyWallets(context.Background())
		if err != nil || len(ws) != 1 || ws[0].Balances[0].Amount != "1.5" {
			t.Fatalf("wallets %v, err %v", ws, err)
		}
	}
	if logins.Load() != 1 {
		t.Fatalf("%d logins, want 1", logins.Load())
	}
}

func TestUsers_FollowsTheCursor(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		page := map[string]any{"requestId": "r", "code": codeOk, "message": "ok"}
		if r.URL.Query().Get("cursor") == "" {
			page["data"], page["nextCursor"] = []User{{Username: "a"}}, "c1"
		} else {
			page["data"] = []User{{Username: "b"}}
		}
		_ = json.NewEncoder(w).Encode(page)
	})
	us, err := c.Users(context.Background())
	if err != nil || len(us) != 2 || us[1].Username != "b" {
		t.Fatalf("users %v, err %v", us, err)
	}
}
