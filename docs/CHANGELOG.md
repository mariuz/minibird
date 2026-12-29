# Changelog

Each `## vX.Y.Z` section is used as the notes of that GitHub release.

## v0.4.14 — 2026-12-29

`env --embedded`: a shell's programs open the database themselves, without a
server.

### New

- **`minibird env --embedded`** prints `run --embedded`'s variables for a
  shell (`sh`, `powershell`, `cmd`, `dotenv`), so programs started from it
  open the database themselves, without a server; it clears a server's
  `DATABASE_URL`, `FIREBIRD_HOST` and `FIREBIRD_PORT`.

## v0.4.13 — 2026-12-28

Databases on Firebird 4, and the Docker image's variables to choose a new
database's user, password, page size and character set.

### New

- **`FIREBIRD_USER`, `FIREBIRD_PASSWORD`, `FIREBIRD_ROOT_PASSWORD`,
  `FIREBIRD_DATABASE_PAGE_SIZE`, `FIREBIRD_DATABASE_DEFAULT_CHARSET`** when a
  database is made, as in Firebird's official Docker image (also as
  `*_FILE`): a user of your own that owns the database (with the admin role)
  instead of SYSDBA, SYSDBA's password, the page size and the default
  character set. `clone` keeps the source's user.
- **Firebird 4 databases:** `minibird init --firebird 4` makes a database on
  Firebird 4.0.6, downloaded once (21 MB, checked against its release's
  SHA256SUMS) and kept in the cache; the database stays on Firebird 4 for
  every command, and `upgrade-db` moves it to Firebird 5. `minibird fetch 4`
  downloads it ahead of time (`--file` for an archive you have), `minibird
  versions` lists the Firebird versions minibird runs, and `prune` keeps the
  download. Linux x64 and Windows x64 only: Firebird 4 was released for no
  other platform minibird supports.

## v0.4.12 — 2026-12-26

`status` lists the server's clients and exits with codes scripts can test;
Windows servers with clients connected stop cleanly.

### New

- **`minibird status`** lists the server's clients (program, pid, address,
  user, connected for) and exits like `pg_ctl status`: 0 while a server
  runs, 3 when none does, 4 when the directory isn't a minibird database.
  minibird's own looks at the server (`status`, `serve --idle`'s checks)
  aren't counted as clients, so polling `status` doesn't keep an idle
  server up.

### Fixed

- Windows: stopping a server that still had clients connected (with
  `stop`, Ctrl-C or `--idle`) left it waiting on a confirmation dialog
  nobody sees, until minibird killed it after 5 s and `serve` exited with an
  error. minibird now disconnects the clients first, as Firebird does itself
  on Linux and macOS, so the server shuts down cleanly.

## v0.4.11 — 2026-12-11

Copy a database while it runs, and a Windows fix for using several databases
at once.

### New

- **`minibird clone app.fbdb test.fbdb`** copies a database into a new one,
  also while it runs: the running server copies it with Firebird's `nbackup`,
  consistently while clients keep writing; a database with no server is
  copied as a file. For test fixtures, or a branch to try a migration on.

### Fixed

- Windows: a database couldn't be created or opened embedded while another
  database's server ran ("Wrong file for memory mapping"). Firebird names its
  shared memory there without the lock directory, so all databases on one
  Firebird runtime now share a lock directory, as with an installed Firebird.
  Servers started by older minibird versions should be restarted.

## v0.4.10 — 2026-12-11

A command to clean old Firebird runtimes out of the cache, and a recipe for
testing against Firebird in CI.

### New

- **`minibird prune [--dry-run]`** deletes the Firebird runtimes of other
  minibird versions from the cache (about 70 MB each, left behind by updates)
  and unfinished unpackings, and says how much space it freed. A runtime a
  running minibird uses is kept: minibird now holds a shared lock on the
  runtime's `.inuse` file while it runs.
- README: *Testing in CI*, a GitHub Actions job that tests against Firebird
  through `minibird run`, and *Cleaning the cache*.

## v0.4.9 — 2026-12-11

Programs can open the database themselves, with no server, as with SQLite.

### New

- **`minibird run --embedded app.fbdb -- <command>`** runs a program that
  opens the database itself, with no server or port, as with SQLite. It gets
  `FIREBIRD_DSN` (the database file), `FIREBIRD` (the database's Firebird
  directory) and `MINIBIRD_CLIENT_LIB`, for drivers that load Firebird's
  client library (Python's `firebird-driver`, PHP, C/C++, Delphi, Jaybird's
  native mode). minibird keeps servers and other commands out meanwhile;
  `status` and `stop` say who has the database.
- The Python example reports `(embedded)` when it runs that way; CI runs it
  both ways.

### Upgrading

`minibird update`, `brew upgrade minibird`, or the install script.
Databases are unchanged.

## v0.4.8 — 2026-12-11

A server in the background: start it, follow its logs, stop it.

### New

- **`minibird serve --detach`** runs the server in the background and returns
  once it listens, printing how to connect. It stops by itself after 10
  minutes without clients (`--idle` changes that; `--idle off` never) and
  keeps running when the terminal closes.
- **`minibird stop <db.fbdb>`** stops a server started by `serve`, in the
  background or in a terminal, and waits until it has.
- **`minibird logs [-f] [-n LINES] <db.fbdb>`** shows, or follows, the
  background server's messages and Firebird's `firebird.log`.
- `minibird status` says which `minibird` command started the server, its
  pid and the server's uptime.

### Changed

- `serve` prints `DATABASE_URL` escaped, as `url` and `env` do.
- `--idle off` (or `0`) is accepted, meaning no idle stop.

### Upgrading

`minibird update`, `brew upgrade minibird`, or the install script.
Databases are unchanged. A server started by v0.4.7 or older can't be
stopped with `minibird stop`; stop it as before (Ctrl-C), then restart it
with this version.

## v0.4.7 — 2026-12-11

Connect any tool to a running server, and restore SQL dumps.

### New

- **`minibird url <db.fbdb>`** prints the running server's `DATABASE_URL`,
  and **`minibird env <db.fbdb>`** its connection settings (the variables
  `run` sets) for a shell: `eval "$(minibird env app.fbdb)"`.
  `--format powershell` (the default on Windows), `cmd` or `dotenv` (for a
  `.env` file).
- **`minibird restore` loads SQL scripts**: a `.sql` file, or `-` for
  standard input, such as `minibird dump` output. The script runs in a new
  database and replaces the data only if all of it succeeded.

### Changed

- `DATABASE_URL` escapes the user and password as URLs require, so a
  password set with `passwd --stdin` containing `@`, `:` or `/` no longer
  breaks it.

### Other

- The Node.js example needs node-firebird 2.22 or later, which encrypts
  with ChaCha64 like Firebird's own clients (before, only Arc4); CI checks
  that.
- The Homebrew formula has a `livecheck` block: `brew livecheck minibird`
  reports the latest release.
- The README's *How it works* has an architecture diagram, and
  [`docs/ROADMAP.md`](ROADMAP.md) lists what's planned.

### Upgrading

`minibird update`, `brew upgrade minibird`, or the install script.
Databases are unchanged.

## v0.4.6 — 2026-12-04

Ready for Firebird 6: databases can be upgraded across Firebird versions.

### New

- **`minibird upgrade-db <db.fbdb>`** brings a database to the on-disk
  structure (ODS) of this minibird's Firebird:

  ```bash
  minibird upgrade-db --check app.fbdb   # what it would do
  minibird upgrade-db app.fbdb
  ```

  - Across Firebird majors (Firebird 5's ODS 13 to Firebird 6's ODS 14, once
    minibird ships Firebird 6): it backs the data and security databases up
    with the last minibird release of the old Firebird, downloaded and
    checksum-verified (or `--from path/to/old-minibird`), restores them with
    its own Firebird, and keeps the old files in `pre-upgrade/`. Data,
    sequence and identity values and the password carry over.
  - Within a major (ODS 13.0 from Firebird 4 under Firebird 5): upgraded in
    place with `gfix -upgrade`, after copying the files to `pre-upgrade/`.
  - `--force` rebuilds through a backup and restore even when nothing needs
    upgrading.

  Tested in CI against the latest Firebird 6 development snapshot. minibird
  itself still ships Firebird 5.0.4.

### Changed

- Commands refuse a database from another Firebird major with what to do
  (`minibird upgrade-db`, or a newer minibird) instead of Firebird's
  "unsupported on-disk structure".
- The security database's file name comes from the Firebird runtime
  (`security5.fdb` now, `security6.fdb` with Firebird 6) and is kept in
  `minibird.json`; existing databases keep `security5.fdb`.
- Building: `scripts/fetch-runtime.sh` takes a downloaded Firebird package
  (`FB_TARBALL`), such as a snapshot.

### Upgrading

`minibird update`, `brew upgrade minibird`, or the install script.
Databases are unchanged.

## v0.4.5 — 2026-12-03

A server that stops by itself when nobody uses it.

### New

- **`minibird serve --idle DURATION`** stops the server once no client has
  been connected for that long, then exits with status 0:

  ```bash
  minibird serve --idle 10m app.fbdb
  ```

  Handy for a development database that shouldn't keep running after you're
  done. Every connection counts, including other minibird commands using the
  server; Firebird's own internal connections don't. minibird looks for
  clients every third of the duration (between 1 and 30 seconds) and stops
  only after at least the whole duration without one, cleanly. Durations are
  written like `30s`, `10m` or `1h30m`.

### Upgrading

`minibird update`, `brew upgrade minibird`, or the install script.
Databases are unchanged.

## v0.4.4 — 2026-11-30

Export a database as SQL or CSV, and use it from Go, Python and Node.js.

### New

- **`minibird dump <db.fbdb>`** writes the database as SQL: the schema with
  every row as an `INSERT`, then the sequence and identity values. Load it
  into a new database:

  ```bash
  minibird dump app.fbdb > app.sql
  minibird init copy.fbdb
  minibird sql copy.fbdb -q -b -i app.sql
  ```

  The rows come after the tables and before indexes, foreign keys and
  triggers, so they load in any order and no trigger changes them. Every
  Firebird type round-trips exactly: NUMERIC, INT128 and DECFLOAT, dates and
  times with their time zone regions, text and binary blobs of any size.
  `--schema-only`, `--data-only`, `--table T` and `-o file` pick what to
  write; a dump that fails writes nothing. Computed and array columns are
  left out (arrays with a warning).
- **`minibird csv <db.fbdb> <table | "SELECT ...">`** writes a table or a
  query as CSV with a header row: NULL as an empty field, binary as hex,
  dates and times in ISO 8601.
- **Driver examples** in `examples/`, run in CI on Linux, macOS and Windows:
  Go with `nakagami/firebirdsql`, Python with `firebird-driver` and
  minibird's own client library, Node.js with `node-firebird`. The README's
  *Using it from your code* shows each. node-firebird can only encrypt with
  Arc4 (RC4); the README says how to refuse that cipher.

### Fixed

- **macOS:** programs loading minibird's client library themselves
  (`MINIBIRD_CLIENT_LIB`, e.g. Python's `firebird-driver`) failed with
  *Library not loaded: @rpath/lib/libtommath.dylib*. The macOS runtime's
  libraries now find each other without an rpath.

### Upgrading

`minibird update`, `brew upgrade minibird`, or the install script.
Databases are unchanged.

## v0.4.3 — 2026-11-29

Change a database's password, and serve it beyond this machine.

### New

- **`minibird passwd <db.fbdb>`** gives the database's user a new random
  password and prints it. `--stdin` reads one you choose instead, which keeps
  it out of your shell history and the process list:

  ```bash
  minibird passwd app.fbdb
  printf '%s\n' "$NEW_PASSWORD" | minibird passwd --stdin app.fbdb
  ```

  It changes the user in the database's `security5.fdb` and in
  `minibird.json`, with the database stopped or through its running server.
- **`--listen ADDR`** for `serve` and `run` (or `"listen"` in
  `minibird.json`) makes the server reachable from other machines:

  ```bash
  minibird serve --listen 0.0.0.0 --port 3050 app.fbdb
  ```

  For any address but loopback, connections must be encrypted
  (`WireCrypt = Required`) and only SRP logins are accepted. Firebird 3 and
  newer clients encrypt by default. Without `--listen`, servers stay on
  `127.0.0.1`. Change the password before you share the port.

### Changed

- A database's `firebird.conf` can no longer set what minibird writes itself:
  `RemoteServicePort`, `RemoteBindAddress`, `SecurityDatabase`,
  `DatabaseAccess`, `ServerMode`, `AuthServer`, `UserManager`, the Windows
  IPC names, and `WireCrypt` beyond this machine. minibird leaves those lines
  out (they appear as comments in `run/root/firebird.conf`); use `--port`,
  `--listen` and `minibird.json` instead. With both present, Firebird used
  minibird's value on Linux and the file's on Windows, so v0.4.1's "your
  settings come last, so they win" was wrong on Linux. Every other setting
  works as before.

### Upgrading

`minibird update`, `brew upgrade minibird`, or the install script.
Databases are unchanged.

## v0.4.2 — 2026-11-29

A fix for stopping the server on Windows.

### Fixed

- **Windows:** the server now shuts down cleanly when minibird stops it (at the
  end of `minibird run`, or Ctrl-C in `minibird serve`). minibird used to send
  it Ctrl-Break, which Firebird's Windows server ignores, so it was killed
  after 5 seconds every time: each `run` took 5 s longer and open
  transactions were rolled back. minibird now closes the server's window,
  Firebird's own shutdown path. A server that still has clients connected
  asks for confirmation in a dialog nobody sees, so minibird still ends that
  one after 5 s.

### Other

- CI's GitHub Actions run on Node 24, and the end-to-end test fails if the
  server ever has to be killed.

### Upgrading

`minibird update`, `brew upgrade minibird`, or the install script.
Databases are unchanged.

## v0.4.1 — 2026-11-28

A Homebrew tap, and a fix for databases in some directories.

### Homebrew

On macOS and Linux (Intel and ARM), minibird's repository is its own tap:

```bash
brew tap mariuz/minibird https://github.com/mariuz/minibird
brew trust mariuz/minibird
brew install mariuz/minibird/minibird
```

Recent Homebrew versions only load formulae from taps you trust; with an
older one, skip the `brew trust` line. Upgrade with `brew upgrade minibird`:
for a Homebrew install, `minibird update` and the update notice point you
there, and `MINIBIRD_AUTO_UPDATE` leaves it alone. Each release updates
`Formula/minibird.rb`.

### Fixed

- Creating or opening a database could fail with *Invalid include operator
  ... File to include not found* in some directories (seen in Homebrew's
  test directory on Linux). Firebird finds an included config file by listing
  every directory on its path, which fails on some file systems and through
  symbolic links. minibird now copies the database's `firebird.conf` into the
  generated server config instead of including it. Your settings still come
  last, so they win as before.

### Upgrading

`minibird update`, or the install script. Databases are unchanged.

## v0.4.0 — 2026-11-28

One-line installs, and minibird can now update itself.

### Install

Linux and macOS (and Windows in Git Bash):

```bash
curl -fsSL https://raw.githubusercontent.com/mariuz/minibird/main/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/mariuz/minibird/main/install.ps1 | iex
```

The scripts pick the binary for your system, check it against the release's
`SHA256SUMS`, and install it as `minibird`: in `~/.local/bin` (or
`/usr/local/bin` as root), or on Windows in `%LOCALAPPDATA%\Programs\minibird`,
which is added to your user `PATH`. `MINIBIRD_INSTALL_DIR` and
`MINIBIRD_VERSION` choose another folder or release.

### New

- **`minibird update`** replaces the binary with the latest release, or a given
  one (`minibird update v0.4.0`). It checks the download against
  `SHA256SUMS` and runs it once before swapping it in. `--check` only reports.
  An install in `/usr/local/bin` needs `sudo minibird update`.
- **Update check:** once a day minibird asks GitHub in the background which
  release is the latest, and the next command run in a terminal says when
  there's a newer one. `MINIBIRD_AUTO_UPDATE=1` installs it instead (taking
  effect from the following command); `MINIBIRD_NO_UPDATE_CHECK=1` turns the
  check off.
- Releases include `SHA256SUMS` for all five binaries.

### Changed

- `minibird <name>` only opens or creates a database when the name ends in
  `.fbdb` or is already a minibird database. A mistyped command
  (`minibird updat`) used to create a database of that name; it's now an
  error. For a new database with another name, use `minibird sql <name>`.

### Upgrading

v0.3.0 and older have no `update` command, so upgrade once with the install
script above (or download the binary again); later versions update
themselves. Databases are unchanged, and so is the embedded Firebird 5.0.4.

## v0.3.0 — 2026-11-27

minibird now embeds **Firebird 5.0.4** (build 1812), the latest 5.0 release,
on all five platforms.

### Downloads

| Platform | File |
|---|---|
| Linux x86-64 (glibc 2.35+) | `minibird-linux-x64` |
| Linux arm64 (glibc 2.35+) | `minibird-linux-arm64` |
| macOS Apple Silicon (11+) | `minibird-macos-arm64` |
| macOS Intel (11+) | `minibird-macos-x64` |
| Windows x64 (10+) | `minibird-windows-x64.exe` |

On macOS, run `xattr -d com.apple.quarantine minibird-macos-*` once after a
browser download (the binaries aren't notarized).

### Changes

- Firebird 5.0.4 instead of 5.0.3. See Firebird's
  [5.0.4 release notes](https://github.com/FirebirdSQL/firebird/releases/tag/v5.0.4)
  for its fixes.
- README: build status and latest release badges, and a section on
  releasing.
- Releases take their notes from `docs/CHANGELOG.md`.

### Upgrading

Databases made by earlier versions open unchanged: 5.0.3 and 5.0.4 use the
same on-disk structure (ODS 13.1). The new binary unpacks its runtime into a
new cache directory; the old `5.0.3.1683-*` ones (about 75 MB each) can be
deleted.

## v0.2.0 — 2026-11-26

minibird now runs on macOS and Windows as well as Linux: one executable per
platform, each embedding the official Firebird 5.0.3 release for it.

### Downloads

| Platform | File |
|---|---|
| Linux x86-64 (glibc 2.35+) | `minibird-linux-x64` |
| Linux arm64 (glibc 2.35+) | `minibird-linux-arm64` |
| macOS Apple Silicon (11+) | `minibird-macos-arm64` |
| macOS Intel (11+) | `minibird-macos-x64` |
| Windows x64 (10+) | `minibird-windows-x64.exe` |

On macOS, a binary downloaded in a browser is quarantined because it isn't
notarized. Run this once before starting it:

```bash
xattr -d com.apple.quarantine minibird-macos-*
```

### New

- **macOS builds** (Intel and Apple Silicon), from Firebird's macOS package.
  ICU and libtommath come with it.
- **Windows x64 build**, from Firebird's Windows zip, which brings ICU and
  the MSVC runtime. Needs no administrator rights: the database's Firebird
  directory links to the runtime with directory junctions.
- On Windows each database's server gets its own `IpcName` and
  `RemotePipeName`, so several minibird servers, or an installed Firebird,
  don't clash.
- The server ends with minibird on every platform: a parent-death signal on
  Linux, a job object on Windows. On macOS, the next minibird command on that
  database stops a server left behind by a minibird that was killed.
- `MINIBIRD_CLIENT_LIB` names the platform's client library
  (`libfbclient.so.2`, `libfbclient.dylib` or `fbclient.dll`).
- Building: `make build TARGET=<os>-<arch>` cross-compiles any of the five
  targets. `scripts/fetch-runtime.sh` unpacks the macOS `.pkg` with `pkgutil`
  or `7z`, and the Windows `.zip` with Python.

### Fixed

- Databases whose path goes through a symbolic link (on macOS, anything under
  `/tmp` or `/var`) failed to open with *Invalid include operator ... File to
  include not found*. minibird now resolves links in database and cache paths.
- When a Firebird tool failed inside a minibird step (for example
  `creating user: ...`), the error message was dropped and only the exit code
  was left. It's printed now.

### Known limitations

- No Windows arm64 build: Firebird 5 doesn't publish one.
- On Windows the server is stopped with Ctrl-Break and ended if it's still
  running after 5 s. Firebird's data files survive that, but an unfinished
  transaction is rolled back.

### Upgrading

Databases made by v0.1.0 work unchanged. The new binary unpacks its runtime
into a new cache directory, so the old one (`~/.cache/minibird/5.0.3.1683-*`,
about 75 MB) can be deleted.

## v0.1.0 — 2026-11-26

First release: Firebird SQL 5.0.3 as a single executable for Linux x86-64
and arm64.

- A `.fbdb` directory is a database: `minibird.json` (user, generated
  password, port), `data.fdb`, its own `security5.fdb` and `firebird.conf`.
- `minibird app.fbdb` opens an SQL shell and creates the database if needed.
  `schema`, `backup`, `restore`, `tool` (gbak, gfix, gstat, nbackup, ...) and
  `status` work on the file directly (Firebird embedded).
- `serve` runs a server on 127.0.0.1. `run app.fbdb -- <command>` starts one,
  gives the command `DATABASE_URL`, `FIREBIRD_DSN`, `ISC_USER` and the rest,
  and stops the server when the command ends. While a server runs, the other
  commands connect through it.
- The Firebird runtime (with libtommath and ICU) is embedded zstd-compressed
  and unpacked to the user cache on first use.
