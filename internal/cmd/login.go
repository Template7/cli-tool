package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/Template7/cli-tool/internal/api"
	"github.com/Template7/cli-tool/internal/google"
	"github.com/urfave/cli/v3"
)

const loginTimeout = 5 * time.Minute

func loginCommand() *cli.Command {
	return &cli.Command{
		Name:  "login",
		Usage: "Sign in as the admin with Google, in the browser",
		Description: "The session is kept in your config directory for the other commands, until `logout`,\n" +
			"30 minutes without use, or 24 hours.",
		Flags: []cli.Flag{
			&cli.IntFlag{
				Name:    "port",
				Usage:   "local port Google sends the browser back to; http://localhost:<port>/ must be a redirect URI of the OAuth client",
				Value:   8765,
				Sources: cli.EnvVars("T7_LOGIN_PORT"),
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			e, err := newEnv(cmd)
			if err != nil {
				return err
			}
			return login(ctx, e, int(cmd.Int("port")), openBrowser)
		},
	}
}

func logoutCommand() *cli.Command {
	return &cli.Command{
		Name:  "logout",
		Usage: "End the admin session",
		Action: func(ctx context.Context, cmd *cli.Command) error {
			e, err := newEnv(cmd)
			if err != nil {
				return err
			}
			err = e.api.Logout(ctx, e.store)
			if errors.Is(err, api.ErrNotLoggedIn) {
				fmt.Println("not logged in")
				return nil
			}
			if err != nil {
				return fmt.Errorf("the session may still be open, try again: %w", err)
			}
			fmt.Println("logged out")
			return nil
		},
	}
}

func login(ctx context.Context, e *env, port int, open func(url string) error) error {
	clientId, err := e.api.GoogleClientId(ctx)
	if err != nil {
		return err
	}
	if clientId == "" {
		return errors.New("Google sign-in isn't set up on this backend (auth.google in its config)") //nolint:staticcheck // a name
	}

	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	show := func(url string) {
		fmt.Fprintf(os.Stderr, "Sign in with Google in your browser. If it doesn't open, go to:\n\n%s\n\n", url)
		if err := open(url); err != nil {
			e.log.With("error", err.Error()).Debug("could not open the browser")
		}
	}
	err = google.SignIn(ctx, clientId, port, show, func(ctx context.Context, idToken string) error {
		s, err := e.api.LoginWithGoogle(ctx, idToken)
		if err != nil {
			return err
		}
		return e.store.Save(s)
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("gave up waiting for the sign-in")
	}
	if err != nil {
		return err
	}
	fmt.Printf("logged in to %s as the admin\n", e.endpoint)
	return nil
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Run()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Run()
	default:
		return exec.Command("xdg-open", url).Start() // may run as long as the browser
	}
}
