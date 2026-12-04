package cmd

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func TestDecide(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	const threshold = 700

	for range 1000 {
		// over the threshold: always withdraw, at most threshold
		a := decide(rng, map[string]int64{"usd": 5, "jpy": 701}, threshold, true)
		if a.kind != "withdraw" || a.currency != "jpy" || a.amount < 1 || a.amount > threshold {
			t.Fatalf("over threshold: %+v", a)
		}

		// empty wallet: deposit
		a = decide(rng, nil, threshold, true)
		if a.kind != "deposit" || !slices.Contains(currencies, a.currency) || a.amount < 1 || a.amount >= maxDeposit {
			t.Fatalf("empty wallet: %+v", a)
		}

		// nobody to pay: deposit
		if a = decide(rng, map[string]int64{"usd": 10}, threshold, false); a.kind != "deposit" {
			t.Fatalf("no receiver: %+v", a)
		}

		// money: transfer within the balance, or sometimes deposit
		a = decide(rng, map[string]int64{"ntd": 3}, threshold, true)
		switch a.kind {
		case "transfer":
			if a.currency != "ntd" || a.amount < 1 || a.amount > 3 {
				t.Fatalf("transfer: %+v", a)
			}
		case "deposit":
		default:
			t.Fatalf("with money: %+v", a)
		}
	}
}

func TestWholeUnits(t *testing.T) {
	for in, want := range map[string]int64{"0": 0, "12.9": 12, "100": 100, "-3": 0, "x": 0, "0.0001": 0} {
		if got := wholeUnits(in); got != want {
			t.Errorf("wholeUnits(%q) = %d, want %d", in, got, want)
		}
	}
}
