package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/Template7/cli-tool/internal/api"
	"github.com/urfave/cli/v3"
)

func usersCommand() *cli.Command {
	return &cli.Command{
		Name:  "users",
		Usage: "Create, list and delete the test users",
		Commands: []*cli.Command{
			{
				Name:  "create",
				Usage: "Create and activate the test users <prefix>001 to <prefix>NNN; existing ones are kept",
				Flags: []cli.Flag{
					&cli.IntFlag{Name: "count", Aliases: []string{"n"}, Usage: "how many test users", Value: 10},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					e, admin, err := setupAdmin(ctx, cmd)
					if err != nil {
						return err
					}
					n := int(cmd.Int("count"))
					if n < 1 || n > 999 {
						return errors.New("--count must be 1 to 999")
					}
					_, err = ensureUsers(ctx, e, admin, n)
					return err
				},
			},
			{
				Name:  "list",
				Usage: "List the test users",
				Action: func(ctx context.Context, cmd *cli.Command) error {
					e, admin, err := setupAdmin(ctx, cmd)
					if err != nil {
						return err
					}
					us, err := e.testUsers(ctx, admin)
					if err != nil {
						return err
					}
					if len(us) == 0 {
						fmt.Printf("no test users with the prefix %q\n", e.prefix)
						return nil
					}
					rows := make([][]string, len(us))
					for i, u := range us {
						rows[i] = []string{u.Username, u.Status, u.UserId}
					}
					table(os.Stdout, "USERNAME\tSTATUS\tUSER ID", rows)
					return nil
				},
			},
			{
				Name: "delete",
				Usage: "Delete the test users. The backend keeps a user whose wallet holds money, so their " +
					"balances are withdrawn first (a withdraw request each, approved by the admin)",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "yes", Aliases: []string{"y"}, Usage: "really delete; without it, only list who would be deleted"},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					e, admin, err := setupAdmin(ctx, cmd)
					if err != nil {
						return err
					}
					return deleteUsers(ctx, e, admin, cmd.Bool("yes"))
				},
			},
		},
	}
}

func setupAdmin(ctx context.Context, cmd *cli.Command) (*env, *api.Client, error) {
	e, err := newEnv(cmd)
	if err != nil {
		return nil, nil, err
	}
	admin, err := e.api.Admin(ctx, e.store)
	if err != nil {
		return nil, nil, err
	}
	return e, admin, nil
}

// ensureUsers makes sure test users 1 to n exist and are activated, and returns
// them.
func ensureUsers(ctx context.Context, e *env, admin *api.Client, n int) ([]api.User, error) {
	existing, err := e.testUsers(ctx, admin)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]api.User, len(existing))
	for _, u := range existing {
		byName[u.Username] = u
	}

	var out []api.User
	created, activated, kept := 0, 0, 0
	for i := 1; i <= n; i++ {
		name := e.username(i)
		log := e.log.With("username", name)
		u, ok := byName[name]
		switch {
		case !ok:
			id, code, err := admin.CreateUser(ctx, api.CreateUser{Username: name, Password: e.userPassword, Nickname: name})
			if err != nil {
				return nil, fmt.Errorf("create %s: %w", name, err)
			}
			if err := activate(ctx, admin, id, code); err != nil {
				return nil, fmt.Errorf("activate %s: %w", name, err)
			}
			u = api.User{UserId: id, Username: name, Role: "user", Status: "activated"}
			created++
			log.Debug("created")
		case u.Status == "initialized":
			if err := activate(ctx, admin, u.UserId, ""); err != nil {
				return nil, fmt.Errorf("activate %s: %w", name, err)
			}
			u.Status = "activated"
			activated++
			log.Debug("activated")
		default:
			kept++
		}
		out = append(out, u)
	}
	fmt.Printf("test users %s to %s: %d created, %d activated, %d already there\n",
		e.username(1), e.username(n), created, activated, kept)
	return out, nil
}

// activate activates the user with the code, or with a new one if code is "".
func activate(ctx context.Context, admin *api.Client, userId, code string) error {
	if code == "" {
		c, err := admin.NewActivationCode(ctx, userId)
		if err != nil {
			return err
		}
		code = c
	}
	return admin.ActivateUser(ctx, userId, code)
}

func deleteUsers(ctx context.Context, e *env, admin *api.Client, really bool) error {
	us, err := e.testUsers(ctx, admin)
	if err != nil {
		return err
	}
	if len(us) == 0 {
		fmt.Printf("no test users with the prefix %q\n", e.prefix)
		return nil
	}
	if !really {
		for _, u := range us {
			fmt.Println(u.Username)
		}
		fmt.Printf("%d test users would be deleted; run again with --yes to delete them\n", len(us))
		return nil
	}

	deleted, failed := 0, 0
	for _, u := range us {
		log := e.log.With("username", u.Username)
		if err := drain(ctx, e, admin, u); err != nil {
			log.With("error", err.Error()).Warn("could not empty the wallet")
		}
		if err := admin.DeleteUser(ctx, u.UserId); err != nil {
			failed++
			log.With("error", err.Error()).Warn("not deleted")
			continue
		}
		deleted++
		log.Debug("deleted")
	}
	fmt.Printf("%d test users deleted, %d not\n", deleted, failed)
	if failed > 0 {
		return fmt.Errorf("%d test users not deleted", failed)
	}
	return nil
}

// drain withdraws everything in the user's wallet: a withdraw request per
// currency, approved by the admin. Only an activated user can ask.
func drain(ctx context.Context, e *env, admin *api.Client, u api.User) error {
	if u.Status != "activated" {
		return nil
	}
	c, err := e.api.Login(ctx, u.Username, e.userPassword)
	if err != nil {
		return err
	}
	// a pending request could hold the money, or block a new one
	if err := cancelPending(ctx, c); err != nil {
		return err
	}
	w, err := wallet(ctx, c)
	if err != nil {
		return err
	}
	for _, b := range w.Balances {
		if !positive(b.Amount) {
			continue
		}
		m := api.Money{Currency: b.Currency, Amount: jsonNumber(b.Amount), Note: "template7-cli: empty before delete"}
		r, err := c.Request(ctx, api.Withdraw, w.Id, m)
		if err != nil {
			return fmt.Errorf("withdraw %s %s: %w", b.Amount, b.Currency, err)
		}
		if _, err := approve(ctx, admin, r); err != nil {
			return fmt.Errorf("approve withdrawing %s %s: %w", b.Amount, b.Currency, err)
		}
	}
	return nil
}
