// Package google gets a Google ID token through the user's browser: Google sends
// the browser back to a page this package serves on localhost (OpenID Connect,
// response_type=id_token, so no client secret is needed).
package google

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	//go:embed answer.html
	answerHtml []byte
	//go:embed answer.js
	answerJs []byte
)

var errFailed = errors.New("sign-in with Google failed, try again")

// SignIn has show present Google's sign-in page, waits for the browser to come
// back to http://localhost:<port>/ and passes the ID token to accept, whose
// result it returns (and shows in the browser). accept must have the token
// verified: here only the nonce is checked.
func SignIn(ctx context.Context, clientId string, port int, show func(url string), accept func(ctx context.Context, idToken string) error) error {
	listeners, err := listen(port)
	if err != nil {
		return err
	}
	state, nonce := rand.Text(), rand.Text()
	done := make(chan error, 1)
	var once sync.Once

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", static("text/html; charset=utf-8", answerHtml))
	mux.HandleFunc("GET /answer.js", static("text/javascript; charset=utf-8", answerJs))
	mux.HandleFunc("POST /answer", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		// another page or an old tab: not our answer, keep waiting
		if r.PostFormValue("state") != state {
			http.Error(w, "This isn't the sign-in the CLI is waiting for.", http.StatusBadRequest)
			return
		}
		handled := false
		once.Do(func() {
			handled = true
			err := finish(ctx, r, nonce, accept)
			if err != nil {
				http.Error(w, "Not signed in: "+err.Error(), http.StatusForbidden)
			} else {
				_, _ = fmt.Fprintln(w, "Signed in. You can close this tab and go back to the terminal.")
			}
			done <- err
		})
		if !handled {
			http.Error(w, "This sign-in was already used.", http.StatusConflict)
		}
	})

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	for _, l := range listeners {
		go func() { _ = srv.Serve(l) }()
	}
	defer func() {
		// lets the browser get its answer
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if srv.Shutdown(sctx) != nil {
			_ = srv.Close()
		}
	}()

	show("https://accounts.google.com/o/oauth2/v2/auth?" + url.Values{
		"client_id":     {clientId},
		"redirect_uri":  {fmt.Sprintf("http://localhost:%d/", port)},
		"response_type": {"id_token"},
		"scope":         {"openid email"},
		"state":         {state},
		"nonce":         {nonce},
		"prompt":        {"select_account"},
	}.Encode())

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func finish(ctx context.Context, r *http.Request, nonce string, accept func(context.Context, string) error) error {
	if r.PostFormValue("error") == "access_denied" {
		return errors.New("sign-in with Google was cancelled")
	}
	idToken := r.PostFormValue("id_token")
	if idToken == "" || tokenNonce(idToken) != nonce {
		return errFailed
	}
	return accept(ctx, idToken)
}

// listen takes the port on both loopback addresses, since the browser may use
// either for localhost. It never listens on other interfaces.
func listen(port int) ([]net.Listener, error) {
	p := strconv.Itoa(port)
	v4, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", p))
	if err != nil {
		return nil, fmt.Errorf("wait for the browser: %w", err)
	}
	v6, err := net.Listen("tcp6", net.JoinHostPort("::1", p))
	switch {
	case err == nil:
		return []net.Listener{v4, v6}, nil
	case errors.Is(err, syscall.EADDRINUSE):
		// the browser could hand the token to whoever has it
		_ = v4.Close()
		return nil, fmt.Errorf("wait for the browser: %w", err)
	default: // no IPv6 here
		return []net.Listener{v4}, nil
	}
}

func static(contentType string, body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		h := w.Header()
		h.Set("Content-Type", contentType)
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'")
		_, _ = w.Write(body)
	}
}

// tokenNonce reads the nonce of a JWT without verifying it.
func tokenNonce(jwt string) string {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Nonce string `json:"nonce"`
	}
	_ = json.Unmarshal(b, &claims)
	return claims.Nonce
}
