package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/Template7/cli-tool/internal/api"
	"github.com/urfave/cli/v3"
)

func demoCommand() *cli.Command {
	return &cli.Command{
		Name:  "demo",
		Usage: "Walk test users 001 and 002 through a deposit, a transfer and a withdrawal, and show the history",
		Description: "001 asks to deposit 500 usd and the admin approves; 001 transfers 120 usd to 002;\n" +
			"002 asks to withdraw 20 usd and the admin approves. Both are created if missing.",
		Action: func(ctx context.Context, cmd *cli.Command) error {
			e, admin, err := setupAdmin(ctx, cmd)
			if err != nil {
				return err
			}
			return demo(ctx, e, admin)
		},
	}
}

func demo(ctx context.Context, e *env, admin *api.Client) error {
	us, err := ensureUsers(ctx, e, admin, 2)
	if err != nil {
		return err
	}
	var cs [2]*api.Client
	var ws [2]api.Wallet
	for i, u := range us {
		if cs[i], err = e.api.Login(ctx, u.Username, e.userPassword); err != nil {
			return err
		}
		if ws[i], err = wallet(ctx, cs[i]); err != nil {
			return err
		}
	}
	a, b := us[0].Username, us[1].Username

	step := func(what string, do func() error) error {
		if err := do(); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		fmt.Println("✓", what)
		return nil
	}
	request := func(i int, kind string, amount int64) func() error {
		return func() error {
			r, err := cs[i].Request(ctx, kind, ws[i].Id, money("usd", amount, "template7-cli demo"))
			if err != nil {
				return err
			}
			r, err = approve(ctx, admin, r)
			if err == nil && r.Status != "approved" {
				err = fmt.Errorf("request %s is %s", r.Id, r.Status)
			}
			return err
		}
	}

	if err := step(a+" deposits 500 usd (request, approved by the admin)", request(0, api.Deposit, 500)); err != nil {
		return err
	}
	if err := step(a+" transfers 120 usd to "+b, func() error {
		return cs[0].Transfer(ctx, ws[0].Id, ws[1].Id, money("usd", 120, "template7-cli demo"))
	}); err != nil {
		return err
	}
	if err := step(b+" withdraws 20 usd (request, approved by the admin)", request(1, api.Withdraw, 20)); err != nil {
		return err
	}

	for i, u := range us {
		w, err := wallet(ctx, cs[i])
		if err != nil {
			return err
		}
		h, err := cs[i].History(ctx, w.Id, 5)
		if err != nil {
			return err
		}
		fmt.Printf("\n%s  balance: %s\n", u.Username, balances(w))
		rows := make([][]string, len(h))
		for j, x := range h {
			rows[j] = []string{time.UnixMilli(x.Timestamp).Format(time.DateTime), x.Direction, x.Amount + " " + x.Currency, x.BalanceBefore + " → " + x.BalanceAfter}
		}
		table(os.Stdout, "TIME\tWHAT\tAMOUNT\tBALANCE", rows)
	}
	return nil
}
