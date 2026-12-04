package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/urfave/cli/v3"
)

func seedCommand() *cli.Command {
	return &cli.Command{
		Name:  "seed",
		Usage: "Deposit money into every activated test user's wallet (admin deposit)",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "currency", Aliases: []string{"c"}, Usage: "ntd, usd, jpy or cny", Value: "usd"},
			&cli.IntFlag{Name: "amount", Aliases: []string{"a"}, Usage: "whole units per user", Value: 1000},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			e, admin, err := setupAdmin(ctx, cmd)
			if err != nil {
				return err
			}
			amount := int64(cmd.Int("amount"))
			if amount < 1 {
				return errors.New("--amount must be at least 1")
			}
			currency := cmd.String("currency")

			us, err := e.testUsers(ctx, admin)
			if err != nil {
				return err
			}
			seeded := 0
			for _, u := range us {
				if u.Status != "activated" {
					continue
				}
				c, err := e.api.Login(ctx, u.Username, e.userPassword)
				if err != nil {
					return err
				}
				w, err := wallet(ctx, c)
				if err != nil {
					return err
				}
				if err := admin.Deposit(ctx, w.Id, money(currency, amount, "template7-cli seed")); err != nil {
					return fmt.Errorf("deposit to %s: %w", u.Username, err)
				}
				seeded++
				e.log.With("username", u.Username).Debug("seeded")
			}
			fmt.Printf("deposited %d %s into %d test users' wallets\n", amount, currency, seeded)
			return nil
		},
	}
}
