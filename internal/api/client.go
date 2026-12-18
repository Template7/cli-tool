// Package api is a client for the Template7 backend's HTTP API.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Template7/common/logger"
)

// Response codes the tool acts on; see the backend's internal/t7Error.
const (
	codeOk = 3000

	CodeUserAlreadyExist       = 1033
	CodeInsufficientBalance    = 1047
	CodeInvalidRefreshToken    = 1054
	CodeTooManyRequests        = 1057
	CodeWalletNotEmpty         = 1060
	CodeBalanceLimitExceeded   = 1063
	CodeTooManyPendingRequests = 1065
	CodeRequestNotPending      = 1067
)

const (
	maxBody     = 4 << 20
	maxAttempts = 4 // per request, when the backend answers 429
	maxWait     = 70 * time.Second
	reLoginIn   = 30 * time.Second // log in again or refresh this long before the token expires
)

// Error is a response the backend refused.
type Error struct {
	Status    int
	Code      int
	Message   string
	RequestId string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%d %s (code %d, request %s)", e.Status, e.Message, e.Code, e.RequestId)
}

// HasCode reports whether err is a backend Error with the code.
func HasCode(err error, code int) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// Client calls the backend; Login (a user) and Admin return one that sends the
// account's token.
type Client struct {
	base string
	http *http.Client
	log  *logger.Logger
	auth *session
}

// New returns a client for the backend at base, e.g. http://localhost:31080.
func New(base string, log *logger.Logger) *Client {
	return &Client{
		base: strings.TrimRight(base, "/"),
		http: &http.Client{Timeout: 30 * time.Second},
		log:  log.WithService("api"),
	}
}

type session struct {
	username, password string
	store              SessionStore // the admin's, instead of a password

	mu      sync.Mutex
	token   string
	expires time.Time
}

// Login logs in and returns a client that acts as the account. It logs in
// again by itself when the token is about to expire.
func (c *Client) Login(ctx context.Context, username, password string) (*Client, error) {
	u := *c
	u.auth = &session{username: username, password: password}
	if _, err := u.token(ctx); err != nil {
		return nil, err
	}
	return &u, nil
}

// Username is the account the client acts as, or "".
func (c *Client) Username() string {
	if c.auth == nil {
		return ""
	}
	return c.auth.username
}

func (c *Client) token(ctx context.Context) (string, error) {
	s := c.auth
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store != nil {
		return c.storedToken(ctx, s.store)
	}
	if s.token != "" && time.Until(s.expires) > reLoginIn {
		return s.token, nil
	}

	var data tokens
	body := map[string]string{"username": s.username, "password": s.password}
	if err := c.anon().call(ctx, http.MethodPost, "/api/v1/login/native", body, nil, &data); err != nil {
		return "", fmt.Errorf("log in as %s: %w", s.username, err)
	}
	s.token = data.AccessToken
	s.expires = data.expires()
	return s.token, nil
}

// envelope is the body of every backend response.
type envelope struct {
	RequestId  string          `json:"requestId"`
	Code       int             `json:"code"`
	Message    string          `json:"message"`
	Data       json.RawMessage `json:"data"`
	NextCursor string          `json:"nextCursor"`
}

// call sends the request and decodes the response's data into out (if not
// nil). It returns the next-page cursor of list responses. On 429 it waits as
// long as Retry-After says and tries again.
func (c *Client) call(ctx context.Context, method, path string, body any, header map[string]string, out any) error {
	_, err := c.callPage(ctx, method, path, body, header, out)
	return err
}

func (c *Client) callPage(ctx context.Context, method, path string, body any, header map[string]string, out any) (string, error) {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return "", err
		}
		payload = b
	}

	for attempt := 1; ; attempt++ {
		env, wait, err := c.send(ctx, method, path, payload, header)
		if err == nil {
			if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
				if err := json.Unmarshal(env.Data, out); err != nil {
					return "", fmt.Errorf("%s %s: decode data: %w", method, path, err)
				}
			}
			return env.NextCursor, nil
		}
		if wait == 0 || attempt == maxAttempts {
			return "", err
		}
		c.log.With("path", path).With("wait", wait.String()).Info("the backend's rate limit is reached, waiting")
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(wait):
		}
	}
}

// send makes one attempt; wait > 0 means the backend asked to try again later.
func (c *Client) send(ctx context.Context, method, path string, payload []byte, header map[string]string) (*envelope, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	if c.auth != nil {
		t, err := c.token(ctx)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Authorization", "Bearer "+t)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, 0, fmt.Errorf("%s %s: read body: %w", method, path, err)
	}

	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, 0, fmt.Errorf("%s %s: %s: not a backend response: %.200s", method, path, resp.Status, raw)
	}
	if resp.StatusCode == http.StatusOK && env.Code == codeOk {
		return &env, 0, nil
	}

	apiErr := &Error{Status: resp.StatusCode, Code: env.Code, Message: env.Message, RequestId: env.RequestId}
	if resp.StatusCode == http.StatusTooManyRequests && env.Code == CodeTooManyRequests {
		return nil, retryAfter(resp.Header.Get("Retry-After")), apiErr
	}
	return nil, 0, apiErr
}

func retryAfter(v string) time.Duration {
	s, err := strconv.Atoi(v)
	if err != nil || s <= 0 {
		return time.Second
	}
	return min(time.Duration(s)*time.Second, maxWait)
}
