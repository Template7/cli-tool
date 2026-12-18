<p>
  <img align="left" src="resource/readme/logo.png">
</p>

# Template7-CLI-Tool

[![test](https://github.com/Template7/cli-tool/actions/workflows/test.yaml/badge.svg)](https://github.com/Template7/cli-tool/actions/workflows/test.yaml)

`template7-cli` seeds and exercises a [Template7 backend](https://github.com/Template7/backend)
through its HTTP API: it creates test users, funds them, lets them move money at random while
the admin reviews their requests, and cleans up afterwards.

<br/>

Meant for local and test environments: it creates, funds and deletes accounts. It talks to the
API only, never to the database, so it always sees the backend's own rules (activation,
deposit and withdraw requests, rate limits).

## Install

```sh
go install github.com/Template7/cli-tool/cmd/template7-cli@latest
# or
make build            # ./bin/template7-cli
make image            # docker image template7-cli:<version>
```

## Before you start

The tool acts as the backend's one admin, who signs in with Google. Set that up once: see "The
admin account" in the [backend's README](https://github.com/Template7/backend#the-admin-account),
and add `http://localhost:8765/` to the OAuth client's authorized redirect URIs. Then:

```sh
export T7_ENDPOINT=http://localhost:31080   # the default; the local Helm install's NodePort
template7-cli login                         # opens the browser
```

The session is saved per backend, in a file only you can read, under your config directory
(`~/Library/Application Support/template7-cli` on macOS, `~/.config/template7-cli` on Linux).
Anyone who has the file is the admin until the session ends: with `template7-cli logout`, after 30
minutes without use, or after 24 hours. On a remote machine, forward the port
(`ssh -L 8765:localhost:8765 ...`) and open the printed address in your own browser.

## Commands

```sh
template7-cli login                  # sign in as the admin, with Google
template7-cli logout                 # end that session
template7-cli users create -n 10     # create and activate fakeuser001..fakeuser010 (existing ones are kept)
template7-cli users list
template7-cli seed -c usd -a 1000    # deposit 1000 usd into each test user's wallet
template7-cli demo                   # deposit -> transfer -> withdraw with users 001 and 002, then show the history
template7-cli simulate -d 5m         # random deposits, withdrawals and transfers; the admin reviews the requests
template7-cli users delete           # list who would be deleted
template7-cli users delete --yes     # empty their wallets, then delete them
```

`simulate` runs every activated test user at once. Each one, every `--rest` (1.5s):

- over `--threshold` (700) of a currency: asks to withdraw 1 to 700 of it;
- nothing to spend (and 1 turn in 5 anyway): asks to deposit 1 to 999 of a random currency;
- otherwise: transfers part of a balance to another test user.

Meanwhile the admin approves the test users' pending requests (never anyone else's), and rejects
the ones the backend will not carry out. When the run ends, the requests still pending are
cancelled, and a table shows what happened and each user's balance.

The backend allows 60 money requests a minute per account, so the admin's approvals are the
bottleneck: expect "too many requests of this kind waiting for approval" in the table. When
the backend says to wait, the tool waits (and says so).

`users delete` empties each test user's wallet first (cancels their pending requests, then a
withdraw request per currency, approved by the admin), because the backend refuses to delete a
user whose wallet holds money. It never touches the admin or users without the prefix.

## Options

| Flag | Env | Default | |
|:-----|:----|:--------|:-|
| `--endpoint`, `-e` | `T7_ENDPOINT` | `http://localhost:31080` | backend base URL |
| `--prefix`, `-p` | `T7_PREFIX` | `fakeuser` | test users are `<prefix>001`, `<prefix>002`, ... |
| `--user-password` | `T7_USER_PASSWORD` | `fake-password` | the test users' password |
| `login --port` | `T7_LOGIN_PORT` | `8765` | local port Google returns the browser to; must match the redirect URI |
| `--log-level` | `T7_LOG_LEVEL` | `info` | logs go to stderr, results to stdout |

`template7-cli <command> --help` lists each command's own flags.

## Develop

Needs Go 1.26 or newer. `make check` runs what CI runs: tests (with `-race`), golangci-lint and
govulncheck. The API client is tested against `httptest` servers; to try the whole tool, run it
against a local backend (see the [deployment repo](https://github.com/Template7/deployment)).

| Path | What |
|:-----|:-----|
| `cmd/template7-cli` | `main` |
| `internal/cmd` | the commands, and the simulation's choice of move |
| `internal/google` | the browser sign-in |
| `internal/api` | client for the backend's HTTP API: login, session refresh, 429 retries with `Retry-After`, idempotency keys on money calls |
