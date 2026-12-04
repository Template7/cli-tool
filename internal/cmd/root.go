// Package cmd holds the template7-cli commands.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Template7/cli-tool/internal/api"
	"github.com/Template7/common/logger"
	"github.com/urfave/cli/v3"
	"golang.org/x/term"
)

// App is the template7-cli command line.
func App(version string) *cli.Command {
	return &cli.Command{
		Name:    "template7-cli",
		Usage:   "Seed and exercise a Template7 backend with test users",
		Version: version,
		Description: "Test users are named <prefix>001, <prefix>002, ... and share one password.\n" +
			"Admin commands log in as the admin made with `backend create-admin`; the password\n" +
			"comes from T7_ADMIN_PASSWORD or, on a terminal, a prompt.\n\n" +
			"Meant for local and test environments: it creates, funds and deletes accounts.",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "endpoint",
				Aliases: []string{"e"},
				Usage:   "backend base URL",
				Value:   "http://localhost:31080",
				Sources: cli.EnvVars("T7_ENDPOINT"),
			},
			&cli.StringFlag{
				Name:    "admin",
				Usage:   "admin username",
				Value:   "admin",
				Sources: cli.EnvVars("T7_ADMIN_USERNAME"),
			},
			&cli.StringFlag{
				Name:    "prefix",
				Aliases: []string{"p"},
				Usage:   "username prefix of the test users (at least 3 characters)",
				Value:   "fakeuser",
				Sources: cli.EnvVars("T7_PREFIX"),
			},
			&cli.StringFlag{
				Name:    "user-password",
				Usage:   "password of the test users (at least 8 characters)",
				Value:   "fake-password",
				Sources: cli.EnvVars("T7_USER_PASSWORD"),
			},
			&cli.StringFlag{
				Name:    "log-level",
				Usage:   "debug, info, warn or error",
				Value:   "info",
				Sources: cli.EnvVars("T7_LOG_LEVEL"),
			},
		},
		Commands: []*cli.Command{usersCommand(), seedCommand(), simulateCommand(), demoCommand()},
	}
}

// env is what every command needs, from the global flags.
type env struct {
	api          *api.Client
	log          *logger.Logger
	endpoint     string
	adminName    string
	prefix       string
	userPassword string
}

func newEnv(cmd *cli.Command) (*env, error) {
	e := &env{
		endpoint:     cmd.String("endpoint"),
		adminName:    cmd.String("admin"),
		prefix:       cmd.String("prefix"),
		userPassword: cmd.String("user-password"),
	}
	if len(e.prefix) < 3 {
		return nil, errors.New("--prefix must be at least 3 characters")
	}
	if len(e.userPassword) < 8 {
		return nil, errors.New("--user-password must be at least 8 characters")
	}
	e.log = logger.New(cmd.String("log-level"), "console", "")
	e.api = api.New(e.endpoint, e.log)
	return e, nil
}

// admin logs in as the admin.
func (e *env) admin(ctx context.Context) (*api.Client, error) {
	pw := os.Getenv("T7_ADMIN_PASSWORD")
	if pw == "" {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return nil, errors.New("set T7_ADMIN_PASSWORD (stdin is not a terminal, so there is no prompt)")
		}
		fmt.Fprintf(os.Stderr, "password for %s: ", e.adminName)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return nil, err
		}
		pw = string(b)
	}
	return e.api.Login(ctx, e.adminName, pw)
}

// username is the name of the i-th test user, from 1.
func (e *env) username(i int) string {
	return fmt.Sprintf("%s%03d", e.prefix, i)
}

// isTestUser reports whether u is one of the test users: a plain user whose
// name has the prefix. The admin never is.
func (e *env) isTestUser(u api.User) bool {
	return u.Role == "user" && strings.HasPrefix(u.Username, e.prefix)
}

// testUsers returns the test users, by name.
func (e *env) testUsers(ctx context.Context, admin *api.Client) ([]api.User, error) {
	all, err := admin.Users(ctx)
	if err != nil {
		return nil, err
	}
	var out []api.User
	for _, u := range all {
		if e.isTestUser(u) {
			out = append(out, u)
		}
	}
	sortUsers(out)
	return out, nil
}
