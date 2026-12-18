package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Session is a signed-in admin's tokens, kept between commands.
type Session struct {
	Endpoint     string    `json:"endpoint"`
	AccessToken  string    `json:"accessToken"`
	Expires      time.Time `json:"expires"` // of the access token
	RefreshToken string    `json:"refreshToken"`
}

func (s Session) fresh() bool { return s.AccessToken != "" && time.Until(s.Expires) > reLoginIn }

// ErrNotLoggedIn: there is no saved session, or the backend ended it.
var ErrNotLoggedIn = errors.New("not logged in as the admin: run `template7-cli login`")

// SessionStore keeps one Session. Load returns ErrNotLoggedIn when there is none.
type SessionStore interface {
	Load() (Session, error)
	Save(Session) error
	Delete() error
}

// tokens is what the login and refresh routes return.
type tokens struct {
	AccessToken  string `json:"accessToken"`
	ExpiresIn    int64  `json:"expiresIn"`
	RefreshToken string `json:"refreshToken"`
}

func (t tokens) expires() time.Time { return time.Now().Add(time.Duration(t.ExpiresIn) * time.Second) }

func (c *Client) newSession(t tokens) Session {
	return Session{Endpoint: c.base, AccessToken: t.AccessToken, Expires: t.expires(), RefreshToken: t.RefreshToken}
}

// GoogleClientId is the OAuth client the backend accepts ID tokens for; "" when
// Google sign-in isn't configured there.
func (c *Client) GoogleClientId(ctx context.Context) (string, error) {
	var data struct {
		ClientId string `json:"clientId"`
	}
	err := c.anon().call(ctx, http.MethodGet, "/api/v1/login/google", nil, nil, &data)
	return data.ClientId, err
}

// LoginWithGoogle starts an admin session with a Google ID token.
func (c *Client) LoginWithGoogle(ctx context.Context, idToken string) (Session, error) {
	var t tokens
	if err := c.anon().call(ctx, http.MethodPost, "/api/v1/login/google", map[string]string{"idToken": idToken}, nil, &t); err != nil {
		return Session{}, err
	}
	return c.newSession(t), nil
}

// Admin returns a client that acts as the admin with the stored session, which
// it refreshes when needed.
func (c *Client) Admin(ctx context.Context, store SessionStore) (*Client, error) {
	u := *c
	u.auth = &session{username: "admin", store: store}
	if _, err := u.token(ctx); err != nil {
		return nil, err
	}
	return &u, nil
}

// Logout ends the stored session at the backend and forgets it. It returns
// ErrNotLoggedIn if it was already over.
func (c *Client) Logout(ctx context.Context, store SessionStore) error {
	admin, err := c.Admin(ctx, store)
	if err != nil {
		return err
	}
	err = admin.call(ctx, http.MethodPost, "/api/v1/logout", nil, nil, nil)
	var e *Error
	if err != nil && (!errors.As(err, &e) || e.Status != http.StatusUnauthorized) {
		return err
	}
	return store.Delete()
}

// storedToken returns the stored access token, refreshed if it is about to
// expire. Each refresh token works only once, so the store is read every time:
// another template7-cli may have refreshed the session meanwhile. Two doing so at
// the same moment get the same new token (the backend allows 30 s for that).
func (c *Client) storedToken(ctx context.Context, store SessionStore) (string, error) {
	s, err := store.Load()
	if err != nil {
		return "", err
	}
	if s.fresh() {
		return s.AccessToken, nil
	}
	var t tokens
	err = c.anon().call(ctx, http.MethodPost, "/api/v1/login/refresh", map[string]string{"refreshToken": s.RefreshToken}, nil, &t)
	if HasCode(err, CodeInvalidRefreshToken) {
		if err := store.Delete(); err != nil {
			return "", err
		}
		return "", ErrNotLoggedIn
	}
	if err != nil {
		return "", fmt.Errorf("refresh the admin session: %w", err)
	}
	s = c.newSession(t)
	if err := store.Save(s); err != nil {
		return "", fmt.Errorf("save the admin session: %w", err)
	}
	return s.AccessToken, nil
}

// anon is the client without an account.
func (c *Client) anon() *Client {
	a := *c
	a.auth = nil
	return &a
}
