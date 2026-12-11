# Roadmap

What's planned for minibird, and what's done. Released changes are in
[CHANGELOG.md](CHANGELOG.md).

## minibird and minipg

minibird runs without a server by default: Firebird's engine is embedded in
its tools, so `sql`, `dump`, `backup` and the rest open `data.fdb` directly,
and nothing keeps running. minipg needs a PostgreSQL server for everything,
which its commands start in the background and stop when idle. A minibird
server (`serve`, `run`, `serve --detach`) is only for programs that connect
over TCP; with `run --embedded`, programs whose driver loads Firebird's
client library skip it too.

## Next

Features minipg ([progrium/minipg](https://github.com/progrium/minipg),
PostgreSQL as one executable) has and minibird doesn't yet, in order:

| # | Item | Size | Why |
|---|---|---|---|
| 1 | `minibird prune`; a *Testing in CI* README section | Small | Each update leaves the previous Firebird runtime in the cache; a GitHub Actions recipe (`init` + `run -- go test`, cached runtime) |
| 2 | `minibird clone app.fbdb test.fbdb` | Medium | Copy a database while it runs (see below) |
| 3 | `status`: clients, exit code 3 when stopped | Small | Scriptable status, as minipg's |
| 4 | `FIREBIRD_USER` / `FIREBIRD_PASSWORD` at `init` | Small | The same variables as Firebird's official Docker image |
| 5 | `init --firebird 4\|6`, `versions`, `fetch` | Medium | A database on another Firebird line, with the downloads `upgrade-db` already does |

Left out on purpose: several databases per directory (Firebird keeps one
database per file), password-less `--trust` logins (Firebird has nothing like
it over TCP).

## Ideas only Firebird makes possible

| Item | Size | What |
|---|---|---|
| `minibird run --embedded` | Small | Your program opens the database itself, with no server or port, as with SQLite, through the bundled client library. **In progress.** Then `env --embedded` for a shell. |
| `minibird clone` | Medium | `nbackup -L` freezes the database file while it's copied, so a running database can be copied consistently in seconds: test fixtures, a quick branch to try a migration on. minipg can only dump a running database or copy a stopped one. |
| `minibird trace` | Medium | Live SQL statements with their timings through `fbtracemgr` and a ready-made trace configuration, for debugging an app. |
| `minibird replica` | Large | Firebird 4+ replication keeps a read-only copy up to date, in another `.fbdb` or on another machine. No other single-file database ships with this. |
| Browser demo with firebird-wasm | Medium | Firebird compiled to WebAssembly runs in the browser: a demo page where visitors try minibird's SQL without installing anything, like minipg's in-browser demo. Needs firebird-wasm's build and a page on GitHub Pages. |

## Blocked

| Item | Size | Why | Blocked on |
|---|---|---|---|
| homebrew-core | Large | `brew install minibird` without a tap | See below |
| Signed binaries: macOS notarization, Windows code signing | Medium | No macOS quarantine step (`xattr`), no Windows SmartScreen warning | An Apple Developer account ($99 a year) and a Windows code-signing certificate |
| Firebird 6 | Small | Firebird's next major version | Firebird 6.0's release |

### homebrew-core

homebrew-core formulae must build from source, and a self-submitted project
must be notable. That takes:

1. A Firebird formula in homebrew-core (Homebrew has none), or a way to build
   Firebird's client and engine from source inside minibird's formula.
2. A mode of `scripts/fetch-runtime.sh` and the Go build that uses a Firebird
   built from source instead of Firebird's release packages.
3. A repository at least 30 days old (from 2026-12-26).
4. 225 stars, or 90 forks or watchers, for a self-submission; or a
   submission by someone else.

Until then the tap (`brew install mariuz/minibird/minibird`) is the way in.
The formula already has a `livecheck` block, which homebrew-core requires.

### Firebird 6

`upgrade-db` and CI's `upgrade-fb6` job (a Firebird 6 snapshot upgrading a
Firebird 5 database) are in place. When Firebird 6.0 is released:

1. Set `FB_VERSION` / `FB_BUILD` in `scripts/fetch-runtime.sh`.
2. Set `olderEngines` in `upgrade.go` to the last minibird release with
   Firebird 5 for ODS 13.
3. Release as a minor version (0.5.0 or later) with upgrade notes.

## Done

| Item | Release |
|---|---|
| `serve --detach`, `stop`, `logs`; `status` shows who started the server | v0.4.8 |
| `minibird url`, `minibird env`; `restore` loads SQL scripts | v0.4.7 |
| `livecheck` in the Homebrew formula; architecture diagram | v0.4.7 |
| `minibird upgrade-db` across Firebird versions | v0.4.6 |
| `serve --idle`: stop the server when no one is connected | v0.4.5 |
| Data export (`dump`, `csv`) and tested driver examples (Go, Python, Node) | v0.4.4 |
| `minibird passwd`, `--listen` beyond 127.0.0.1 with wire encryption required | v0.4.3 |
| GitHub Actions on Node 24; clean Windows server shutdown | v0.4.2 |
| Homebrew formula | v0.4.1 |
| Install scripts and self-update | v0.4.0 |
| Firebird 5.0.4 | v0.3.0 |
| macOS and Windows builds | v0.2.0 |
| First release: Linux | v0.1.0 |
