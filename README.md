# Yet-Another-Pasting-Service

[![Release](https://img.shields.io/github/v/release/yaps-sh/yaps)](https://github.com/yaps-sh/yaps/releases)
[![License](https://img.shields.io/github/license/yaps-sh/yaps)](./LICENSE)
[![Website](https://img.shields.io/badge/website-yaps.sh-f0a83c)](https://yaps.sh)

A small, self-hostable pasting service. My version of a successor to hastebin before toptal killed it and made it worse
entirely.

Built to be minimal UI and easy to use. No frills. One binary, one SQLite file. No requirement on external dependencies
or services.

YAPS is under active development, there **will** be gaps and breaking changes. See [status](#status) for more info.

## Why?

Most pasting services are abandoned, bloated, or just a lot of UI fluff which gets in the way. I always loved hastebin
because of its simplicity and ease of use. I also wanted some more features on top of hastebin, so I built YAPS.

## Quickstart

1. Download the [latest release](https://github.com/yaps-sh/yaps/releases/latest)
2. Copy the [`config.toml`](./config.example.toml)
3. Run: `./yaps`

By default, YAPS listens on `:3000` (`http.listen_addr`) and stores its database at `data/yaps.db`. See [config](./config.example.toml) for
more configuration options.

### Docker

Save [`compose.example.yml`](./compose.example.yml) as `compose.yml` next to your `config.toml` and run
`docker compose up -d`. In the image, YAPS runs from `/app`: the config is `/app/config.toml`, and the database and
preview images are in `/app/data`.

### Health check

`GET /healthz` returns 200 when YAPS can read its database and 503 when it can't. `yaps healthcheck` asks the running
instance and exits non-zero if it isn't healthy. The Docker image uses it as its health check.

The command reads `config.toml` like the server does. If you start YAPS with `-config`, pass the same flag to the health
check. In a compose file:

```yaml
healthcheck:
  test: ["CMD", "/usr/local/bin/yaps", "-config", "/path/to/config.toml", "healthcheck"]
```

### Accounts

Anyone can paste without an account. To let people sign up, set `accounts.signups` to `"open"` or `"invite"`, and set
`http.contact_url`. Accounts have no passwords or email addresses. People sign in with a passkey, which only works on a domain with HTTPS, or
on localhost. Passkeys belong to the domain in `http.base_url`, so if you change it, nobody can sign in with the passkeys
they have.

### Admins

While there is no admin, YAPS writes a link in its log every time it starts. Open it within an hour to become the first
admin, even when sign-ups are off. After that, admins can make other people admins from the dashboard at `/admin`.

If the only admin is locked out, set `accounts.new_admin_link = true` and restart YAPS to get a new link.

The dashboard is for handling reports, pastes, accounts, invites, bans and requests for data. Admins can open every
paste, including private ones. Set `alerts.webhook_url` to get a message on Discord, or anywhere else that takes JSON,
when someone reports a paste.

YAPS stores IP addresses only as keyed hashes. The key is `app.key`, next to the database. Back it up with the database
and keep it private: without it, bans stop matching.

### Terms and privacy policy

YAPS can show terms of service and a privacy policy, made from templates and the `[policies]` settings. They are off by
default. The templates are a starting point and not legal advice. Whoever runs an instance is responsible for it, for what
people post on it, and for having policies that fit the law where they are. The YAPS project only makes the software and
doesn't run anyone's instance.

## Contributing

### Pre-Requisites

**Go 1.26.5 is required**

templ and sqlc are pinned as Go tools in `go.mod`, so `go tool templ` and `go tool sqlc` always use the versions the
code expects. Nothing to install for them. The `migrate/*` targets need the goose CLI:

```sh
go install github.com/pressly/goose/v3/cmd/goose@latest
```

### Commands

All commands have shortcuts in `Makefile`. Here are some common ones:

- `make generate`, generate templ and sqlc
- `make migrate/up`, run migrations
- `make migrate/create my_migration`, create a new migration

> [!IMPORTANT]
> `go tool templ generate` and `go tool sqlc generate` must run before `go build`. `make generate` runs both.

### Running

GoLand project files are provided in the repository. If you use GoLand you can use its runner to automatically generate
and run YAPS.

## Status

This project is pre-1.0 and under active development. What works today:

- anonymous pastes, from the web or the API
- syntax highlighting
- expiry, up to a limit you set
- burn after read, self-destructing pastes
- raw view and link previews
- rate limits on creating pastes and signing in
- accounts with passkeys
- private, unlisted, and public pastes, and profiles
- terms of service and a privacy policy from templates
- reports, moderation and an admin dashboard

Still to come:

- creating pastes from the console
- password locked pastes
