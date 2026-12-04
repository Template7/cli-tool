package cmd

import "math/rand/v2"

// currencies the backend accepts.
var currencies = []string{"ntd", "usd", "jpy", "cny"}

type action struct {
	kind     string // deposit, withdraw, transfer
	currency string
	amount   int64
}

const (
	maxDeposit    = 1000 // a deposit request is 1 to maxDeposit-1
	depositChance = 5    // 1 in depositChance turns deposits even with money in the wallet
)

// decide picks a test user's next move from its balances (whole units by
// currency):
//   - over threshold in a currency: ask to withdraw 1 to threshold of it;
//   - nothing to spend, nobody to pay, or 1 turn in depositChance: ask to
//     deposit 1 to maxDeposit-1 of a random currency;
//   - otherwise: transfer 1 to all of a held currency to another test user.
func decide(rng *rand.Rand, bal map[string]int64, threshold int64, canTransfer bool) action {
	var held []string
	for _, c := range currencies {
		switch b := bal[c]; {
		case b > threshold:
			return action{kind: "withdraw", currency: c, amount: 1 + rng.Int64N(threshold)}
		case b >= 1:
			held = append(held, c)
		}
	}
	if len(held) == 0 || !canTransfer || rng.IntN(depositChance) == 0 {
		return action{kind: "deposit", currency: currencies[rng.IntN(len(currencies))], amount: 1 + rng.Int64N(maxDeposit-1)}
	}
	c := held[rng.IntN(len(held))]
	return action{kind: "transfer", currency: c, amount: 1 + rng.Int64N(bal[c])}
}
