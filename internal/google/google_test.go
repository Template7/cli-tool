package google

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

func jwt(nonce string) string {
	return "h." + base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, `{"nonce":%q}`, nonce)) + ".s"
}

// signIn runs SignIn with browser playing the user's browser; it gets the
// parameters Google was asked with and a func that posts an answer.
func signIn(t *testing.T, browser func(asked url.Values, post func(url.Values) (int, string)), accept func(context.Context, string) error) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return SignIn(ctx, "cid", freePort(t), func(raw string) {
		u, _ := url.Parse(raw)
		asked := u.Query()
		go browser(asked, func(v url.Values) (int, string) {
			r, err := http.PostForm(asked.Get("redirect_uri")+"answer", v)
			if err != nil {
				return 0, err.Error()
			}
			defer func() { _ = r.Body.Close() }()
			b, _ := io.ReadAll(r.Body)
			return r.StatusCode, string(b)
		})
	}, accept)
}

func TestSignIn(t *testing.T) {
	var got string
	type reply struct {
		status int
		text   string
	}
	replies := make(chan reply, 2)
	err := signIn(t, func(asked url.Values, post func(url.Values) (int, string)) {
		// a stranger's answer is refused and doesn't end the wait
		s, text := post(url.Values{"state": {"other"}, "error": {"access_denied"}})
		replies <- reply{s, text}
		s, text = post(url.Values{"state": {asked.Get("state")}, "id_token": {jwt(asked.Get("nonce"))}})
		replies <- reply{s, text}
	}, func(_ context.Context, idToken string) error { got = idToken; return nil })
	if err != nil || !strings.HasPrefix(got, "h.") {
		t.Fatalf("token %q, err %v", got, err)
	}
	if r := <-replies; r.status != http.StatusBadRequest {
		t.Fatalf("stranger: %+v", r)
	}
	if r := <-replies; r.status != http.StatusOK || !strings.Contains(r.text, "Signed in") {
		t.Fatalf("browser was told %+v", r)
	}
}

func TestSignIn_Fails(t *testing.T) {
	refused := errors.New("this account can't sign in")
	for name, c := range map[string]struct {
		answer func(asked url.Values) url.Values
		want   string
	}{
		"cancelled":     {func(url.Values) url.Values { return url.Values{"error": {"access_denied"}} }, "cancelled"},
		"no token":      {func(url.Values) url.Values { return url.Values{} }, "failed"},
		"not a token":   {func(url.Values) url.Values { return url.Values{"id_token": {"x"}} }, "failed"},
		"another nonce": {func(url.Values) url.Values { return url.Values{"id_token": {jwt("other")}} }, "failed"},
		"not accepted":  {func(a url.Values) url.Values { return url.Values{"id_token": {jwt(a.Get("nonce"))}} }, refused.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			err := signIn(t, func(asked url.Values, post func(url.Values) (int, string)) {
				v := c.answer(asked)
				v.Set("state", asked.Get("state"))
				post(v)
			}, func(context.Context, string) error { return refused })
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestSignIn_PortTaken(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	err = SignIn(context.Background(), "cid", l.Addr().(*net.TCPAddr).Port, func(string) { t.Error("shown") }, nil)
	if err == nil {
		t.Fatal("no error")
	}
}
