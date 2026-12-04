package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
)

const headerIdempotencyKey = "Idempotency-Key"

// --- the signed-in user ---

func (c *Client) Me(ctx context.Context) (User, error) {
	var u User
	err := c.call(ctx, http.MethodGet, "/api/v1/me", nil, nil, &u)
	return u, err
}

func (c *Client) MyWallets(ctx context.Context) ([]Wallet, error) {
	var w []Wallet
	err := c.call(ctx, http.MethodGet, "/api/v1/me/wallets", nil, nil, &w)
	return w, err
}

// Request asks the admin to deposit into or withdraw from the wallet; kind is
// Deposit or Withdraw.
func (c *Client) Request(ctx context.Context, kind, walletId string, m Money) (WalletRequest, error) {
	var r WalletRequest
	err := c.call(ctx, http.MethodPost, "/api/v1/wallets/"+url.PathEscape(walletId)+"/"+kind+"-requests", m, nil, &r)
	return r, err
}

func (c *Client) Transfer(ctx context.Context, fromWalletId, toWalletId string, m Money) error {
	body := struct {
		FromWalletId string `json:"fromWalletId"`
		ToWalletId   string `json:"toWalletId"`
		Money
	}{fromWalletId, toWalletId, m}
	return c.call(ctx, http.MethodPost, "/api/v1/transfer", body, idempotent(), nil)
}

// History returns the wallet's first entries.
func (c *Client) History(ctx context.Context, walletId string, limit int) ([]HistoryEntry, error) {
	var h []HistoryEntry
	err := c.call(ctx, http.MethodGet, "/api/v1/wallets/"+url.PathEscape(walletId)+"/history?limit="+strconv.Itoa(limit), nil, nil, &h)
	return h, err
}

// --- admin ---

// CreateUser creates a user and returns its id and activation code.
func (c *Client) CreateUser(ctx context.Context, u CreateUser) (userId, activationCode string, err error) {
	var data struct {
		UserId         string `json:"userId"`
		ActivationCode string `json:"activationCode"`
	}
	err = c.call(ctx, http.MethodPost, "/admin/v1/users", u, nil, &data)
	return data.UserId, data.ActivationCode, err
}

func (c *Client) ActivateUser(ctx context.Context, userId, activationCode string) error {
	body := map[string]string{"activationCode": activationCode}
	return c.call(ctx, http.MethodPost, "/admin/v1/users/"+url.PathEscape(userId)+"/activate", body, nil, nil)
}

func (c *Client) DeleteUser(ctx context.Context, userId string) error {
	return c.call(ctx, http.MethodDelete, "/admin/v1/users/"+url.PathEscape(userId), nil, nil, nil)
}

// Users returns every user, page by page.
func (c *Client) Users(ctx context.Context) ([]User, error) {
	var all []User
	cursor := ""
	for {
		var page []User
		next, err := c.callPage(ctx, http.MethodGet, "/admin/v1/users?limit=200&cursor="+url.QueryEscape(cursor), nil, nil, &page)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if next == "" || len(page) == 0 {
			return all, nil
		}
		cursor = next
	}
}

// Deposit puts money straight into a wallet.
func (c *Client) Deposit(ctx context.Context, walletId string, m Money) error {
	return c.call(ctx, http.MethodPost, "/admin/v1/wallets/"+url.PathEscape(walletId)+"/deposit", m, idempotent(), nil)
}

// PendingRequests returns up to 200 pending requests of the kind, oldest first.
func (c *Client) PendingRequests(ctx context.Context, kind string) ([]WalletRequest, error) {
	var r []WalletRequest
	err := c.call(ctx, http.MethodGet, "/admin/v1/"+kind+"-requests?status=pending&limit=200", nil, nil, &r)
	return r, err
}

func (c *Client) Approve(ctx context.Context, kind, requestId string) (WalletRequest, error) {
	var r WalletRequest
	err := c.call(ctx, http.MethodPost, "/admin/v1/"+kind+"-requests/"+url.PathEscape(requestId)+"/approve", nil, nil, &r)
	return r, err
}

func (c *Client) Reject(ctx context.Context, kind, requestId, reason string) error {
	body := map[string]string{"reason": reason}
	return c.call(ctx, http.MethodPost, "/admin/v1/"+kind+"-requests/"+url.PathEscape(requestId)+"/reject", body, nil, nil)
}

// idempotent gives a money call a key, so a retried request is applied once.
func idempotent() map[string]string {
	return map[string]string{headerIdempotencyKey: uuid.NewString()}
}

// NewActivationCode replaces the user's activation code and returns the new one.
func (c *Client) NewActivationCode(ctx context.Context, userId string) (string, error) {
	var data struct {
		ActivationCode string `json:"activationCode"`
	}
	err := c.call(ctx, http.MethodPost, "/admin/v1/users/"+url.PathEscape(userId)+"/activation-code", nil, nil, &data)
	return data.ActivationCode, err
}

// MyPendingRequests returns up to 200 of the user's pending requests of the kind.
func (c *Client) MyPendingRequests(ctx context.Context, kind string) ([]WalletRequest, error) {
	var r []WalletRequest
	err := c.call(ctx, http.MethodGet, "/api/v1/me/"+kind+"-requests?status=pending&limit=200", nil, nil, &r)
	return r, err
}

// Cancel withdraws the user's own pending request.
func (c *Client) Cancel(ctx context.Context, kind, requestId string) error {
	return c.call(ctx, http.MethodPost, "/api/v1/me/"+kind+"-requests/"+url.PathEscape(requestId)+"/cancel", nil, nil, nil)
}
