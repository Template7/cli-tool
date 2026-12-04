package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/Template7/cli-tool/internal/api"
)

func sortUsers(us []api.User) {
	slices.SortFunc(us, func(a, b api.User) int { return strings.Compare(a.Username, b.Username) })
}

// positive reports whether the decimal amount is above zero.
func positive(amount string) bool {
	r, ok := new(big.Rat).SetString(amount)
	return ok && r.Sign() > 0
}

// wholeUnits is the decimal amount rounded down to whole units; 0 if it does
// not parse.
func wholeUnits(amount string) int64 {
	r, ok := new(big.Rat).SetString(amount)
	if !ok || r.Sign() <= 0 {
		return 0
	}
	return new(big.Int).Quo(r.Num(), r.Denom()).Int64()
}

func jsonNumber(s string) json.Number { return json.Number(s) }

func money(currency string, amount int64, note string) api.Money {
	return api.Money{Currency: currency, Amount: json.Number(fmt.Sprint(amount)), Note: note}
}

// wallet returns the user's first wallet (every user has one).
func wallet(ctx context.Context, c *api.Client) (api.Wallet, error) {
	ws, err := c.MyWallets(ctx)
	if err != nil {
		return api.Wallet{}, err
	}
	if len(ws) == 0 {
		return api.Wallet{}, fmt.Errorf("%s has no wallet", c.Username())
	}
	return ws[0], nil
}

func balances(w api.Wallet) string {
	var parts []string
	for _, b := range w.Balances {
		if positive(b.Amount) {
			parts = append(parts, b.Amount+" "+b.Currency)
		}
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

func table(w io.Writer, header string, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, header)
	for _, r := range rows {
		_, _ = fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	_ = tw.Flush()
}

// cancelPending cancels the user's pending deposit and withdraw requests.
func cancelPending(ctx context.Context, c *api.Client) error {
	for _, kind := range []string{api.Deposit, api.Withdraw} {
		rs, err := c.MyPendingRequests(ctx, kind)
		if err != nil {
			return err
		}
		for _, r := range rs {
			if err := c.Cancel(ctx, kind, r.Id); err != nil && !api.HasCode(err, api.CodeRequestNotPending) {
				return fmt.Errorf("cancel %s request %s: %w", kind, r.Id, err)
			}
		}
	}
	return nil
}

// approve has the admin approve the request; it returns the request as the
// backend left it.
func approve(ctx context.Context, admin *api.Client, r api.WalletRequest) (api.WalletRequest, error) {
	return admin.Approve(ctx, r.Kind, r.Id)
}
