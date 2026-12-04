package cmd

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/Template7/cli-tool/internal/api"
	"github.com/urfave/cli/v3"
)

func simulateCommand() *cli.Command {
	return &cli.Command{
		Name:  "simulate",
		Usage: "Let the test users move money at random while the admin reviews their requests",
		Description: "Each activated test user loops: over --threshold of a currency, it asks to withdraw\n" +
			"some; with nothing to spend (and 1 turn in 5 anyway) it asks to deposit 1-999 of a random\n" +
			"currency; otherwise it transfers part of a balance to another test user. Meanwhile the\n" +
			"admin approves the test users' pending requests (and only theirs), rejecting the ones\n" +
			"the backend refuses. Create the users first with `users create`.\n\n" +
			"The backend allows 60 money requests a minute per account, the admin's approvals\n" +
			"included; the tool waits when it is told to.",
		Flags: []cli.Flag{
			&cli.DurationFlag{Name: "duration", Aliases: []string{"d"}, Usage: "how long to run", Value: time.Minute},
			&cli.DurationFlag{Name: "rest", Aliases: []string{"r"}, Usage: "pause between a user's moves", Value: 1500 * time.Millisecond},
			&cli.IntFlag{Name: "threshold", Aliases: []string{"t"}, Usage: "withdraw above this balance", Value: 700},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			e, admin, err := setupAdmin(ctx, cmd)
			if err != nil {
				return err
			}
			threshold := int64(cmd.Int("threshold"))
			if threshold < 1 {
				return errors.New("--threshold must be at least 1")
			}
			return simulate(ctx, e, admin, cmd.Duration("duration"), cmd.Duration("rest"), threshold)
		},
	}
}

type simUser struct {
	name   string
	id     string
	wallet string
	c      *api.Client
}

// tally counts outcomes by action, safely across goroutines.
type tally struct {
	mu sync.Mutex
	n  map[string]int
}

func (t *tally) add(ctx context.Context, what string, err error) {
	if ctx.Err() != nil && err != nil {
		return // cut off by the end of the run
	}
	outcome := "ok"
	if err != nil {
		var ae *api.Error
		if errors.As(err, &ae) {
			outcome = ae.Message
		} else {
			outcome = "error: " + err.Error()
		}
	}
	t.mu.Lock()
	t.n[what+"\t"+outcome]++
	t.mu.Unlock()
}

func simulate(ctx context.Context, e *env, admin *api.Client, duration, rest time.Duration, threshold int64) error {
	us, err := e.testUsers(ctx, admin)
	if err != nil {
		return err
	}
	var users []simUser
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
		users = append(users, simUser{name: u.Username, id: u.UserId, wallet: w.Id, c: c})
	}
	if len(users) == 0 {
		return fmt.Errorf("no activated test users with the prefix %q; run `users create` first", e.prefix)
	}
	e.log.With("users", len(users)).With("duration", duration.String()).Info("simulation started")

	ctx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()

	t := &tally{n: map[string]int{}}
	ids := make(map[string]bool, len(users))
	wallets := make([]string, len(users))
	for i, u := range users {
		ids[u.id] = true
		wallets[i] = u.wallet
	}

	var wg sync.WaitGroup
	wg.Go(func() { review(ctx, admin, ids, t) })
	for _, u := range users {
		others := slices.DeleteFunc(slices.Clone(wallets), func(w string) bool { return w == u.wallet })
		wg.Go(func() { play(ctx, u, others, threshold, rest, t) })
	}
	wg.Wait()

	// the run is over: cancel what is still waiting for review, then report
	after := context.WithoutCancel(ctx)
	for _, u := range users {
		if err := cancelPending(after, u.c); err != nil {
			e.log.With("username", u.name).With("error", err.Error()).Warn("could not cancel pending requests")
		}
	}
	report(after, users, t)
	return nil
}

// play is one test user's loop.
func play(ctx context.Context, u simUser, others []string, threshold int64, rest time.Duration, t *tally) {
	rng := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	for ctx.Err() == nil {
		w, err := wallet(ctx, u.c)
		if err != nil {
			t.add(ctx, "read wallet", err)
		} else {
			bal := map[string]int64{}
			for _, b := range w.Balances {
				bal[b.Currency] = wholeUnits(b.Amount)
			}
			a := decide(rng, bal, threshold, len(others) > 0)
			m := money(a.currency, a.amount, "template7-cli simulate")
			switch a.kind {
			case "transfer":
				t.add(ctx, "transfer", u.c.Transfer(ctx, u.wallet, others[rng.IntN(len(others))], m))
			default:
				_, err := u.c.Request(ctx, a.kind, u.wallet, m)
				t.add(ctx, a.kind+" request", err)
			}
		}
		sleep(ctx, rest)
	}
}

// review approves the test users' pending requests until ctx ends. A request
// the backend will not carry out (not enough money, over the balance limit) is
// rejected.
func review(ctx context.Context, admin *api.Client, ids map[string]bool, t *tally) {
	for ctx.Err() == nil {
		for _, kind := range []string{api.Deposit, api.Withdraw} {
			pending, err := admin.PendingRequests(ctx, kind)
			if err != nil {
				t.add(ctx, "list "+kind+" requests", err)
				continue
			}
			for _, r := range pending {
				if !ids[r.UserId] || ctx.Err() != nil {
					continue
				}
				_, err := approve(ctx, admin, r)
				switch {
				case api.HasCode(err, api.CodeRequestNotPending):
					continue
				case api.HasCode(err, api.CodeInsufficientBalance), api.HasCode(err, api.CodeBalanceLimitExceeded):
					t.add(ctx, "approve "+kind, err)
					t.add(ctx, "reject "+kind, admin.Reject(ctx, kind, r.Id, "template7-cli: "+err.Error()))
				default:
					t.add(ctx, "approve "+kind, err)
				}
			}
		}
		sleep(ctx, time.Second)
	}
}

func report(ctx context.Context, users []simUser, t *tally) {
	keys := make([]string, 0, len(t.n))
	for k := range t.n {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	rows := make([][]string, len(keys))
	for i, k := range keys {
		rows[i] = []string{k, strconv.Itoa(t.n[k])}
	}
	fmt.Println()
	table(os.Stdout, "ACTION\tOUTCOME\tCOUNT", rows)

	rows = rows[:0]
	for _, u := range users {
		w, err := wallet(ctx, u.c)
		b := "?"
		if err == nil {
			b = balances(w)
		}
		rows = append(rows, []string{u.name, b})
	}
	fmt.Println()
	table(os.Stdout, "USER\tBALANCE", rows)
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
