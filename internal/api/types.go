package api

import "encoding/json"

// The backend's request and response bodies, for the endpoints the tool uses.
// The backend's api/types and Swagger spec are the reference.

type User struct {
	UserId   string `json:"userId"`
	Username string `json:"username"` // admin list only
	Role     string `json:"role"`
	Status   string `json:"status"`
	Nickname string `json:"nickname"`
	Email    string `json:"email"`
}

type CreateUser struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Nickname string `json:"nickname,omitempty"`
	Email    string `json:"email,omitempty"`
}

type Wallet struct {
	Id       string    `json:"id"`
	Balances []Balance `json:"balances"`
}

type Balance struct {
	Currency string `json:"currency"`
	Amount   string `json:"amount"` // decimal
}

// Money is a currency and an amount, such as usd and "12.5".
type Money struct {
	Currency string      `json:"currency"`
	Amount   json.Number `json:"amount"`
	Note     string      `json:"note,omitempty"`
}

// WalletRequest is a deposit or withdraw request waiting for, or past, the
// admin's review.
type WalletRequest struct {
	Id         string `json:"id"`
	Kind       string `json:"kind"` // deposit, withdraw
	UserId     string `json:"userId"`
	WalletId   string `json:"walletId"`
	Currency   string `json:"currency"`
	Amount     string `json:"amount"`
	Status     string `json:"status"` // pending, approved, rejected, cancelled
	ReviewNote string `json:"reviewNote"`
}

type HistoryEntry struct {
	Direction     string `json:"direction"` // deposit, withdraw, transferIn, transferOut
	Currency      string `json:"currency"`
	Amount        string `json:"amount"`
	BalanceBefore string `json:"balanceBefore"`
	BalanceAfter  string `json:"balanceAfter"`
	Timestamp     int64  `json:"timestamp"` // unix ms
	Note          string `json:"note"`
}

// Kinds of wallet request.
const (
	Deposit  = "deposit"
	Withdraw = "withdraw"
)
