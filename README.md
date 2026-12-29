# minibird

[![build](https://github.com/mariuz/minibird/actions/workflows/build.yml/badge.svg?branch=main)](https://github.com/mariuz/minibird/actions/workflows/build.yml?query=branch%3Amain)
[![release](https://img.shields.io/github/v/release/mariuz/minibird)](https://github.com/mariuz/minibird/releases/latest)
[![homebrew](https://img.shields.io/badge/homebrew-mariuz%2Fminibird-FBB040?logo=homebrew&logoColor=white)](#homebrew)

Firebird SQL as a single executable. One static binary, no install, no
system service: a `.fbdb` directory is the database.

```bash
minibird app.fbdb                     # SQL shell (creates the database)
minibird run app.fbdb -- npm start    # start a server, run your app, stop it
minibird run --embedded app.fbdb -- python app.py   # no server: the app opens the file
minibird serve app.fbdb               # server on 127.0.0.1 until Ctrl-C
```

Inspired by [minipg](https://progrium.github.io/minipg/) (PostgreSQL as a
single executable). Firebird makes this simpler: its engine runs **embedded**
in the client tools, so most commands open the database file directly and
need no server or virtual machine at all.

## Install

**Linux and macOS** (and Windows in Git Bash):

```bash
curl -fsSL https://raw.githubusercontent.com/mariuz/minibird/main/install.sh | sh
```

**Windows** (PowerShell):

```powershell
irm https://raw.githubusercontent.com/mariuz/minibird/main/install.ps1 | iex
```

The scripts download the latest release's binary for your system, check it
against the release's `SHA256SUMS`, and install it as `minibird`:

- `install.sh`: in `~/.local/bin`, or `/usr/local/bin` when run as root.
  It tells you if that folder isn't on your `PATH`.
- `install.ps1`: in `%LOCALAPPDATA%\Programs\minibird`, which it adds to
  your user `PATH`.

Both read `MINIBIRD_INSTALL_DIR` (another folder) and `MINIBIRD_VERSION`
(a release such as `v0.3.0` instead of the latest):

```bash
curl -fsSL https://raw.githubusercontent.com/mariuz/minibird/main/install.sh | MINIBIRD_INSTALL_DIR=/opt/bin MINIBIRD_VERSION=v0.3.0 sh
```

To read a script before running it, download it first:
`curl -fsSLO https://raw.githubusercontent.com/mariuz/minibird/main/install.sh`.

### Homebrew

On macOS and Linux, minibird's own repository is a Homebrew tap:

```bash
brew tap mariuz/minibird https://github.com/mariuz/minibird
brew trust mariuz/minibird
brew install mariuz/minibird/minibird
```

Recent Homebrew versions only load formulae from third-party taps that you
trust (`brew trust`); with an older one, skip that line.

`brew upgrade minibird` updates it. For a Homebrew install, `minibird update`
and the update notice point you to `brew upgrade` instead of replacing the
binary themselves.

### Manual download

Or take the binary for your system from the
[releases](https://github.com/mariuz/minibird/releases) and put it anywhere:

| platform | binary |
|---|---|
| Linux x86-64 (glibc 2.35+) | `minibird-linux-x64` |
| Linux arm64 (glibc 2.35+) | `minibird-linux-arm64` |
| macOS Apple Silicon (11+) | `minibird-macos-arm64` |
| macOS Intel (11+) | `minibird-macos-x64` |
| Windows x64 (10+; also Windows on Arm, emulated) | `minibird-windows-x64.exe` |

```bash
curl -fsSLo minibird https://github.com/mariuz/minibird/releases/latest/download/minibird-linux-x64
chmod +x minibird
```

On macOS, a binary downloaded with a browser is quarantined: run
`xattr -d com.apple.quarantine minibird-macos-*` once (it isn't notarized).
The install script and `minibird update` aren't affected.

To uninstall, delete the binary and the cache (`~/.cache/minibird`,
`~/Library/Caches/minibird` or `%LocalAppData%\minibird`). Your databases
are the `.fbdb` directories, wherever you made them.

### Testing in CI

minibird needs no service container in CI: install it, make a database and
run the tests through `minibird run`, which starts a server, gives the tests
`DATABASE_URL` and the other variables (see [Using it from your
code](#using-it-from-your-code)), and stops it when they end. A GitHub
Actions job:

```yaml
jobs:
  test:
    runs-on: ubuntu-latest     # macos-latest works the same
    env:
      MINIBIRD_VERSION: v0.4.14         # pin the release you tested with
      MINIBIRD_NO_UPDATE_CHECK: "1"
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: stable
      - name: Install minibird
        run: |
          curl -fsSL https://raw.githubusercontent.com/mariuz/minibird/main/install.sh | sh
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"
      - name: Test against Firebird
        run: |
          minibird init test.fbdb
          minibird restore schema.sql test.fbdb       # if you keep the schema as SQL
          minibird run test.fbdb -- go test ./...
```

On a Windows runner, install with `install.ps1` (in a `pwsh` step) and add
`$env:LOCALAPPDATA\Programs\minibird` to `$GITHUB_PATH`. For drivers that load
Firebird's client library, `minibird run --embedded test.fbdb -- pytest`
runs the tests without a server. Nothing needs caching: the Firebird runtime
is inside the binary and takes under a second to unpack.

## Updating

```bash
minibird update            # replace this binary with the latest release
minibird update --check    # only say whether there is one
minibird update v0.3.0     # a given release (also to go back)
```

`update` downloads the release's binary for your system, checks it against
`SHA256SUMS`, runs it once to see that it works, and then replaces the
`minibird` you ran (through a symlink too). It needs the rights to write that
file: an install in `/usr/local/bin` needs `sudo minibird update`. A Homebrew
install is updated with `brew upgrade minibird`.

Automatic updates: once a day minibird asks GitHub, in the background, which
release is the latest: one small request to github.com, which sends nothing
about your databases. When there is a newer one, the next command run in a terminal
says so. With `MINIBIRD_AUTO_UPDATE=1` minibird installs it instead, taking
effect from the following command. `MINIBIRD_NO_UPDATE_CHECK=1` turns the
check off; builds without a release version (`dev`) never check.

### Cleaning the cache

Each Firebird runtime minibird unpacks stays in the cache (about 70 MB).
After an update, the previous release's runtime is left there in case you go
back to it. `minibird prune` deletes every runtime but the one of the
`minibird` you run, and unfinished unpackings older than an hour:

```bash
minibird prune --dry-run   # only say what it would delete
minibird prune
```

It keeps a runtime that a running minibird (a `serve` or `run`, say) still
uses, and the Firebird 4 runtime `minibird fetch 4` downloaded (see
[Firebird 4 databases](#firebird-4-databases)). minibird 0.4.9 and older don't mark the runtime they use, so stop
those first. Databases don't depend on the runtime that made them: one
opened by another minibird links to that minibird's runtime from then on
(a Firebird 4 database, to that minibird's Firebird 4).

## How it works

```mermaid
flowchart LR
  subgraph bin["minibird executable"]
    cli["Go CLI<br/>(init, sql, serve, run, dump...)"]
    rt[("Firebird runtime<br/>runtime.tar.zst")]
  end

  cache[("user cache<br/>~/.cache/minibird/&lt;runtime&gt;/<br/>firebird, isql, gbak, libEngine")]
  rt -- "extracted on first use" --> cache

  subgraph db["app.fbdb/"]
    json["minibird.json<br/>user, password, port"]
    data[("data.fdb")]
    sec[("security5.fdb")]
    conf["firebird.conf<br/>(your settings)"]
    root["run/root<br/>generated FIREBIRD root"]
  end

  cli -- "takes the database's lock" --> db
  cache -. "links" .-> root
  conf -- "copied in" --> root

  cli -- "lock held: sql, schema, backup, tool" --> emb["isql / gbak<br/>embedded engine"]
  emb --> data
  cli -- "run --embedded" --> embapp["your program<br/>(Firebird client library,<br/>FIREBIRD_DSN = data.fdb)"]
  embapp --> data

  cli -- "serve, run" --> srv["Firebird SuperServer<br/>127.0.0.1:port"]
  srv --> data
  srv -- "SRP logins" --> sec

  app["your program<br/>(DATABASE_URL)"] -- TCP --> srv
  other["other minibird commands<br/>while the server runs"] -- TCP --> srv
```

Each command takes the `.fbdb`'s lock. Holding it, minibird opens the
database itself (embedded) or starts a server; if another minibird already
holds it and serves the database, the command connects to that server.

- The binary embeds the official Firebird 5.0.4 release for its platform,
  trimmed to the server, the tools and their plugins: 17 to 21 MB,
  zstd-compressed. The Linux release expects libtommath and ICU from the
  system, so those are bundled too; the macOS and Windows releases bring
  their own.
- On first use it is extracted to the user cache directory
  (`~/.cache/minibird/`, `~/Library/Caches/minibird/`,
  `%LocalAppData%\minibird\`; `MINIBIRD_CACHE` overrides this), one
  directory per Firebird runtime. Later runs reuse it. An update to a
  release with another Firebird leaves the old runtime behind:
  `minibird prune` deletes it (see [Cleaning the cache](#cleaning-the-cache)).
- A database directory holds:

  | file | |
  |---|---|
  | `minibird.json` | user (SYSDBA, or `FIREBIRD_USER`), password (generated; `minibird passwd` changes it), page size, fixed port (0 = any free port), `listen` address |
  | `data.fdb` | the database (UTF8) |
  | `security5.fdb` | this database's own users (`security6.fdb` with Firebird 6; `minibird.json` names it) |
  | `firebird.conf` | your Firebird settings, copied into the generated config at each start (see below) |
  | `run/` | runtime state: generated `FIREBIRD` root, locks, server log |

- Each `.fbdb` has a process lock. Its holder either opens `data.fdb`
  embedded (`sql`, `schema`, `backup`, `tool`, ...) or runs the server
  (`serve`, `run`). While a server runs, the other commands connect to it
  over TCP instead.
- The server is Firebird SuperServer bound to `127.0.0.1` (or the
  [`--listen`](#listening-beyond-this-machine) address), with SRP
  authentication against the database's own security database. It stops when
  `minibird` exits. If `minibird` is killed, the server goes with it on Linux
  (parent-death signal) and Windows (job object); on macOS the next
  `minibird` command on that database stops it.
- `run/root` is the database's `FIREBIRD` directory: its own `firebird.conf`
  (minibird's settings, then your `firebird.conf`) and `databases.conf`, with links to the runtime (symbolic links; on Windows
  junctions and copies, which need no administrator rights). On Windows each
  server also gets its own `IpcName` / `RemotePipeName`, so it doesn't clash
  with other servers or an installed Firebird.
- Your `firebird.conf` can set anything except the settings minibird writes:
  `RemoteServicePort`, `RemoteBindAddress`, `SecurityDatabase`,
  `DatabaseAccess`, `ServerMode`, `AuthServer`, `UserManager` (on Windows also
  `IpcName`, `RemotePipeName`), and `WireCrypt` when the server listens
  beyond this machine. minibird leaves those lines out when it copies the
  file (shown as comments in `run/root/firebird.conf`), because Firebird
  doesn't reliably pick one of two values: the first on Linux, the last on
  Windows. Use `--port`, `--listen` and `minibird.json` for those.
- Stopped databases are plain directories: copy, move or archive them.
  `minibird.json` contains the password, so treat the directory as a secret.

## Commands

```
minibird <db.fbdb> [isql options]        open an SQL shell (creates the database)
minibird init [--firebird 4] <db.fbdb>   create a database (on Firebird 4:
                                        downloaded once)
minibird serve [--port N] [--listen ADDR] [--idle DURATION] [--detach] <db.fbdb>
                                        run a server until Ctrl-C (or idle);
                                        --detach: in the background
minibird stop <db.fbdb>                  stop the database's server
minibird logs [-f] [-n LINES] <db.fbdb>  show (or follow) its logs
minibird run [--port N] [--listen ADDR] <db.fbdb> -- <command> [args]
minibird sql <db.fbdb> [isql options]    open an SQL shell
minibird schema <db.fbdb>                print the database's DDL (isql -x)
minibird dump [--schema-only | --data-only] [--table T]... [-o file] <db.fbdb>
                                        print the schema and data as SQL
minibird csv [--no-header] [-o file] <db.fbdb> <table | "SELECT ...">
                                        print a table or query as CSV
minibird clone <db.fbdb> <new.fbdb>      copy a database, also while it runs
minibird backup <db.fbdb> <file.fbk>     back up with gbak
minibird restore [--replace] <file.fbk | file.sql | -> <db.fbdb>
                                        restore a backup or load an SQL script
minibird tool <db.fbdb> <program> [args] gbak, gfix, gstat, nbackup, isql,
                                        fbsvcmgr, fbtracemgr; "@db" = the database
minibird status <db.fbdb>
minibird url <db.fbdb>                   the running server's DATABASE_URL
minibird env [--embedded] [--format sh|powershell|cmd|dotenv] <db.fbdb>
                                        the running server's connection settings
                                        (--embedded: run --embedded's)
minibird passwd [--stdin] <db.fbdb>      give the database's user a new password
minibird version
minibird versions                        the Firebird versions minibird runs
minibird fetch [--file archive] 4        download Firebird 4 ahead of time
minibird update [--check] [--force] [vX.Y.Z]
minibird prune [--dry-run]               delete Firebird runtimes of other
                                        minibird versions from the cache
minibird upgrade-db [--check] [--force] [--from old-minibird] <db.fbdb>
```

The short form `minibird <name>` needs a name ending in `.fbdb` (or an
existing database), so a mistyped command is an error, not a new database;
`minibird sql <name>` takes any name.

`run` gives the command these variables:

| variable | example |
|---|---|
| `DATABASE_URL` | `firebird://SYSDBA:<password>@127.0.0.1:34421/app` |
| `FIREBIRD_DSN` | `127.0.0.1/34421:app` (isql / fbclient form) |
| `FIREBIRD_HOST`, `FIREBIRD_PORT`, `FIREBIRD_DATABASE` | `127.0.0.1`, `34421`, `app` |
| `ISC_USER`, `ISC_PASSWORD` | read by fbclient-based drivers |
| `MINIBIRD_CLIENT_LIB` | the bundled client library (`libfbclient.so.2`, `libfbclient.dylib`, `fbclient.dll`), for drivers that load one |

The database name on the server (`app` above) is the directory name without
`.fbdb`.

Examples:

```bash
minibird app.fbdb -i schema.sql                # run a script
minibird tool app.fbdb gfix -sweep @db         # sweep
minibird tool app.fbdb nbackup -B 0 @db full.nbk
minibird run app.fbdb -- python -c 'import os; print(os.environ["DATABASE_URL"])'
```

### Running a server in the background

`serve --detach` starts the server in the background and returns once it
listens, so you don't need a second terminal:

```bash
minibird serve --detach app.fbdb       # prints DATABASE_URL and the isql command
eval "$(minibird env app.fbdb)"         # connect this shell's programs
minibird status app.fbdb                # pid, port, who started it, uptime, clients
minibird logs -f app.fbdb               # follow its logs (Ctrl-C ends)
minibird stop app.fbdb
```

`status` lists the server's clients (program, pid, address, user, how long
they have been connected) and exits like `pg_ctl status`: 0 while a server
runs, 3 when none does, 4 when the directory isn't a minibird database. So a
script can wait for or test a server:

```bash
minibird status app.fbdb >/dev/null || minibird serve --detach app.fbdb
```

```
app.fbdb: server pid 41230 on 127.0.0.1:35845, database alias "app"
  started by "minibird serve" (pid 41222), up 12m4s
  2 clients connected:
    isql (pid 41870) from 127.0.0.1/47474 as SYSDBA, for 3m2s
    python3 (pid 41902) from 127.0.0.1/47476 as SYSDBA, for 41s
```

A background server stops by itself after 10 minutes without clients;
`--idle 1h` changes that and `--idle off` keeps it running until
`minibird stop`. It keeps running when the terminal closes, and other
`minibird` commands on the database use it as they use any server.

`minibird stop` stops a server started by `serve`, in the background or in a
terminal, and waits until it has. It leaves alone the server of a
`minibird run`, which stops when its command ends.

`minibird logs` shows the last lines (`-n`, 40 by default) of the
database's logs: `run/serve.log` (what a background `serve` printed: when it
started and stopped, and why) and Firebird's `run/root/firebird.log`
(connection errors and the like); `-f` keeps printing new lines.

### Stopping an idle server

`serve --idle DURATION` stops the server once no client has been connected
for that long, e.g. for a development database that shouldn't keep running
after you're done:

```bash
minibird serve --idle 10m app.fbdb
```

It looks for clients every third of the duration (between 1 and 30
seconds), counting every connection but its own and Firebird's internal ones,
so other `minibird` commands using the server keep it up too. The server stops
cleanly, and `serve` exits with status 0. Durations are written like `30s`,
`10m` or `1h30m`.

### Changing the password

`minibird init` gives the database's user (`SYSDBA`, or `FIREBIRD_USER`: see
below) a random password and saves it in `minibird.json`. `minibird passwd` changes it, in the database's
security database and in `minibird.json`:

```bash
minibird passwd app.fbdb                       # a new random password, printed
printf '%s\n' "$NEW_PASSWORD" | minibird passwd --stdin app.fbdb
```

`--stdin` reads one line, so the password stays out of your shell history and
the process list. It works with the database stopped and while `serve` or
`run` holds it; a program that `run` started still has the old password in its
environment.

### Choosing the user and the database's shape

A new database's user is `SYSDBA` with a random password. The variables of
[Firebird's Docker image](https://github.com/FirebirdSQL/firebird-docker)
change that when the database is made (by `init`, or any command that
creates one):

```bash
FIREBIRD_USER=app FIREBIRD_PASSWORD=secret FIREBIRD_ROOT_PASSWORD=admin minibird init app.fbdb
# Created app.fbdb (Firebird 5.0.4.1812, owned by APP)
```

| variable | |
|---|---|
| `FIREBIRD_USER`, `FIREBIRD_PASSWORD` | the database's user: it owns the database, has the admin role (it can manage users), and is the user minibird saves in `minibird.json` and gives programs (`DATABASE_URL`, `ISC_USER`). Both or neither. A plain name: letters, digits, `_`, `$`, kept in upper case as Firebird does. |
| `FIREBIRD_ROOT_PASSWORD` | `SYSDBA`'s password. Without `FIREBIRD_USER`, `SYSDBA` is the user and this is its password; with it, `SYSDBA` is made only when this is set. |
| `FIREBIRD_DATABASE_PAGE_SIZE` | 4096, 8192, 16384 or 32768 (Firebird's default otherwise) |
| `FIREBIRD_DATABASE_DEFAULT_CHARSET` | the default character set (UTF8 otherwise) |

Each can be read from a file instead: `FIREBIRD_PASSWORD_FILE=/run/secrets/db`
(not both). They're read only when a database is made; later changes go
through `minibird passwd`. `clone` keeps the source's user, with a new
password.

### Listening beyond this machine

Servers listen on `127.0.0.1`. To let other machines connect, give `serve` or
`run` an IP address of this machine, or `0.0.0.0` for every interface (an IPv6
address works too):

```bash
minibird passwd app.fbdb                       # first: not the password you've been sharing
minibird serve --listen 0.0.0.0 --port 3050 app.fbdb
```

Clients then connect to this machine's address, e.g.
`isql -user SYSDBA -password … 192.168.1.10/3050:app`. `"listen"` and `"port"`
in `minibird.json` make those the defaults.

For any address but loopback, minibird requires encrypted connections
(`WireCrypt = Required`; your `firebird.conf` can't turn it off) and only SRP
logins. Firebird 3 and newer clients encrypt by default; older clients and
drivers that turn encryption off can't connect. The password is the only
thing between the network and the database, so use a strong one, and a
firewall where you can. Some drivers, such as node-firebird before 2.22, only encrypt with the
weak RC4 cipher (`Arc4`); add
`WireCryptPlugin = ChaCha64, ChaCha` to your `firebird.conf` to refuse it.

### Upgrading a database to a newer Firebird

Each Firebird major version has its own on-disk structure (ODS): Firebird 5
writes ODS 13.1, Firebird 6 will write ODS 14, and an engine can't open
another major's files. When a minibird with a newer Firebird meets an older
database, commands stop with a message pointing here instead of Firebird's
"unsupported on-disk structure":

```bash
minibird upgrade-db --check app.fbdb    # what it would do
minibird upgrade-db app.fbdb
```

- **A newer Firebird major:** minibird downloads the last minibird release
  with the database's Firebird (checksum-verified, like `minibird update`),
  backs the data and security databases up with it, restores them with its
  own Firebird, and moves the old files to `app.fbdb/pre-upgrade/`. Give
  `--from path/to/old-minibird` to use a minibird you already have instead.
  Data, sequence and identity values and the password all carry over.
- **A newer minor** (ODS 13.0 from Firebird 4 under Firebird 5, such as a
  database made with `init --firebird 4`): upgraded in place with
  `gfix -upgrade`, after copying the files to `pre-upgrade/`; the database
  uses Firebird 5 from then on.
- `--force` rebuilds through a backup and restore even when nothing needs
  upgrading.

Stop the database's server first. The original files stay untouched until
the new ones are ready; delete `pre-upgrade/` once you're happy. A database
from a *newer* Firebird than yours is refused: use a newer minibird.

This is tested in CI against the latest Firebird 6 development snapshot:
Firebird 6 isn't released yet, so minibird itself still ships Firebird 5.

### Firebird 4 databases

minibird embeds Firebird 5. For a database on Firebird 4, to match a
production server still on 4.0:

```bash
minibird init --firebird 4 legacy.fbdb
# Downloading Firebird 4.0.6.3221 for linux-x64
# Created legacy.fbdb (Firebird 4.0.6.3221)
```

The first time, minibird downloads Firebird 4 (21 MB) from the
[`firebird-4.0.6.3221` release](https://github.com/mariuz/minibird/releases/tag/firebird-4.0.6.3221),
checks it against that release's `SHA256SUMS`, and keeps it in its cache.
`minibird fetch 4` downloads it ahead of time (`--file` takes an archive
you downloaded yourself, for machines without internet access), and
`minibird versions` shows what's there.

From then on the database stays on Firebird 4: `minibird.json` records
the version that made it, and every command (`serve`, `run`, `dump`,
`clone`, `backup`...) uses that Firebird. A machine that doesn't have it yet
downloads it when a command first needs it. `minibird upgrade-db` moves the
database to Firebird 5 (ODS 13.0 to 13.1, in place), after which it no
longer opens with Firebird 4.

Firebird 4 was released for Linux x64 and Windows x64 only (its arm64
package is for Android, and there's no macOS one), so on other systems
`--firebird 4` is refused.

### Copying a database: `clone`

```bash
minibird clone app.fbdb test.fbdb     # Cloned app.fbdb to test.fbdb (14 MB, copied by its running server in 0.2 s)
```

`clone` makes a new database directory with a copy of the data, for a test
fixture or a branch to try a migration on. It works while the database is in
use: when a server runs, the server copies the database itself with
Firebird's `nbackup` (a level-0 backup through the service manager), which
keeps the copy consistent while clients go on writing; their changes meanwhile
go to a delta file and are merged back when the copy ends. A database with no
server is copied as a file. A database that `run --embedded` has open can't
be cloned until that ends.

The copy gets its own password, and the source's `firebird.conf` settings,
but not its fixed port or `--listen` address. Like `restore`, it starts a new
security database: users made with `CREATE USER` in the source aren't copied.

### Exporting data

`minibird dump` writes the database as SQL: the schema (`isql -x`) with the
rows as `INSERT` statements, and the sequence and identity values.
`minibird restore` loads it into a new database:

```bash
minibird dump app.fbdb > app.sql               # or -o app.sql
minibird restore app.sql copy.fbdb             # a .sql file, or "-" for standard input
minibird restore --replace app.sql copy.fbdb   # over existing data
```

`restore` runs a script (a file ending in `.sql`, or `-`) in a new, empty
database and stops at the first error; only when all of it succeeded does
the new database replace `data.fdb`, so a failing script leaves the data as
it was. Any other file is taken as a `gbak` backup. To run a script against
the existing data instead, use `minibird sql app.fbdb -q -b -i script.sql`.

The rows go in after the tables and before indexes, foreign keys and
triggers, so they load in any order and no trigger changes them.

- `--schema-only` is the same as `minibird schema`.
- `--data-only` writes only the rows and the sequence and identity values,
  for a database that already has the schema; with foreign keys, load tables
  in an order they accept.
- `--table T` (repeatable) dumps only those tables' rows and identity values.

All of Firebird's types are written exactly: NUMERIC and INT128 as decimals,
DECFLOAT, dates and times as Firebird's own text (time zone regions
included), text and binary blobs of any size. Computed columns are left out
(Firebird computes them again), and so are array columns, with a warning. A
dump reads the database through a server: the running one, or a temporary
one minibird starts on `127.0.0.1`.

`minibird csv` writes one table, or the rows of any `SELECT`, as CSV with a
header row:

```bash
minibird csv app.fbdb customers > customers.csv
minibird csv --no-header app.fbdb "select id, name from customers where active" -o active.csv
```

NULL is an empty field, binary values are hex, and dates and times are ISO
8601. A table name matches without regard to case.

### Using it from your code

`minibird run` starts the server and gives your program its address and
login in the environment (see the table above). These examples, in
[`examples/`](examples/), run in CI on Linux, macOS and Windows:

| language | driver | how it connects | encryption |
|---|---|---|---|
| Go | [`github.com/nakagami/firebirdsql`](https://github.com/nakagami/firebirdsql) (pure Go) | `DATABASE_URL` without `firebird://` | ChaCha64 |
| Python | [`firebird-driver`](https://pypi.org/project/firebird-driver/) (official) | `FIREBIRD_DSN`, `ISC_USER`, `ISC_PASSWORD`, and the bundled client library from `MINIBIRD_CLIENT_LIB` | ChaCha64 |
| Node.js | [`node-firebird`](https://www.npmjs.com/package/node-firebird) (pure JavaScript) | `FIREBIRD_HOST`, `FIREBIRD_PORT`, `FIREBIRD_DATABASE`, `ISC_USER`, `ISC_PASSWORD` | ChaCha64 (2.22 and later; Arc4, RC4, before) |

```bash
minibird run app.fbdb -- go run ./examples/go
minibird run app.fbdb -- python examples/python/app.py     # pip install -r examples/python/requirements.txt
minibird run app.fbdb -- node examples/node/app.js         # cd examples/node && npm install
```

Go, in short:

```go
dsn := strings.TrimPrefix(os.Getenv("DATABASE_URL"), "firebird://")
db, err := sql.Open("firebirdsql", dsn) // import _ "github.com/nakagami/firebirdsql"
```

Python:

```python
from firebird.driver import connect, driver_config
driver_config.fb_client_library.value = os.environ["MINIBIRD_CLIENT_LIB"]
con = connect(os.environ["FIREBIRD_DSN"], user=os.environ["ISC_USER"],
              password=os.environ["ISC_PASSWORD"], charset="UTF8")
```

Node.js (column names come back in upper case):

```js
Firebird.attach({ host: process.env.FIREBIRD_HOST, port: Number(process.env.FIREBIRD_PORT),
  database: process.env.FIREBIRD_DATABASE, user: process.env.ISC_USER,
  password: process.env.ISC_PASSWORD, encoding: 'UTF8' }, (err, db) => { /* ... */ });
```

### Without a server: `run --embedded`

Like minibird's own commands, your program can open the database itself,
with no server and no port, as with SQLite: Firebird's client library, given
a file name, loads the engine into the program.

```bash
minibird run --embedded app.fbdb -- python examples/python/app.py
# python: hello from Python (embedded)
```

`run --embedded` holds the database for the command, so no server or other
`minibird` command opens it meanwhile (Firebird lets one process at a time
open a database embedded), and gives it:

| variable | value |
|---|---|
| `FIREBIRD_DSN`, `FIREBIRD_DATABASE` | the path of `data.fdb` |
| `FIREBIRD` | the database's Firebird directory (`run/root`: its settings, plugins, security database) |
| `FIREBIRD_LOCK`, `FIREBIRD_TMP` | the database's lock and temporary directories |
| `ISC_USER`, `ISC_PASSWORD` | the database's user |
| `MINIBIRD_CLIENT_LIB` | the bundled client library, which the program must load |
| `MINIBIRD_EMBEDDED` | `1` |

There is no `DATABASE_URL`, `FIREBIRD_HOST` or `FIREBIRD_PORT`. It works with
drivers that load Firebird's client library: Python's `firebird-driver` (the
example above, tested in CI), PHP's `pdo_firebird`, C and C++, Delphi and
Free Pascal, Jaybird's native mode. Drivers that only speak the network
protocol, such as the Go and Node.js ones above, need a server: plain
`minibird run`. A database in use (a server running, say) is refused: stop the
server first.

To work from a shell instead, `env --embedded` prints the same variables
(the library search path only on macOS, `DYLD_LIBRARY_PATH`, where Firebird
needs it to find ICU; on Linux and Windows its libraries find each other):

```bash
eval "$(minibird env --embedded app.fbdb)"
python examples/python/app.py               # opens data.fdb itself
```

It also clears `DATABASE_URL`, `FIREBIRD_HOST` and `FIREBIRD_PORT`, which an
earlier `minibird env` may have set. Nothing holds the database once it has
printed, as `run --embedded` does: while one of the shell's programs has it
open, Firebird itself refuses everyone else, a server's clients and other
`minibird` commands included ("Database already opened with engine
instance, incompatible with current"), and the other way round. With a
server running, it's refused: use `minibird env`.

### Connecting from a shell or another tool

While a server runs (`minibird serve`), `minibird url` prints its
`DATABASE_URL` and `minibird env` the variables `run` sets, ready for a
shell, an IDE or a `.env` file:

```bash
minibird serve app.fbdb &                       # or in another terminal
eval "$(minibird env app.fbdb)"                 # sh, bash, zsh
minibird url app.fbdb                           # firebird://SYSDBA:...@127.0.0.1:34421/app
minibird env --format dotenv app.fbdb > .env    # for Docker Compose, dotenv libraries
```

```powershell
minibird env app.fbdb | Invoke-Expression       # PowerShell (the default format on Windows)
```

`--format` is `sh`, `powershell`, `cmd` (`set "NAME=value"` lines for a
batch file) or `dotenv`. The user and password in `DATABASE_URL` are
URL-escaped. Without a running server, both commands say how to start one.

## Building

Go 1.24+, bash and curl. `TARGET` is one of `linux-x64`, `linux-arm64`,
`macos-x64`, `macos-arm64`, `windows-x64` (default `linux-x64`):

```bash
make build                      # downloads Firebird, packs the runtime, builds ./minibird
make test                       # end-to-end test (tests/e2e.sh)
make runtime build TARGET=macos-arm64
```

Every target cross-compiles from any system, with these needs for its runtime:
Linux targets copy the build host's `libtommath1` and ICU (`libicu*`), so build
them on that architecture; macOS packages are unpacked with `pkgutil` (macOS)
or `7z`; Windows zips with Python. The runtime in `runtime/` is for the last
target fetched: run `make runtime` when switching.

`FB_VERSION` / `FB_BUILD` select another Firebird release
(`FB_VERSION=5.0.4 FB_BUILD=1812` by default). CI builds and tests each
target on its own runner (Linux inside Ubuntu 22.04, so the binaries need glibc
2.35 or newer: Ubuntu 22.04+, Debian 12+, RHEL 10+), on every push to any
branch and on pull requests. It can also be run by hand (*Actions → build →
Run workflow*), which never releases.

## Releasing

Releases are made by CI from `main`; nobody needs to push a tag.

1. Set the new version in `VERSION` (for example `0.3.0`, without the `v`).
   It is also what `minibird version` prints.
2. Add a section for it at the top of `docs/CHANGELOG.md`, headed
   `## v0.3.0 — <date>` (or rename the `## Unreleased` section collected
   since the last release). Everything up to the next `## ` heading becomes the
   release notes.
3. Push to a branch first if you want to see CI pass, then push (or merge)
   to `main`.

On a push to `main`, the `release` job of `.github/workflows/build.yml` runs
after all five builds and their tests pass. (The `install` job tests the
install scripts and the Homebrew formula against the release already
published, so it doesn't hold a new release back.) If the tag `v<VERSION>` doesn't
exist yet, it creates it on that commit and publishes the GitHub Release with
the five binaries and their `SHA256SUMS`, which the install scripts and
`minibird update` check. It then writes `Formula/minibird.rb` for that release
(`scripts/homebrew-formula.sh`) and commits it to `main` as
`github-actions[bot]`, so pull before your next change. If it does exist, it does nothing, so ordinary pushes to
`main` don't release.

- **A build fails:** nothing is tagged or released. Fix it and push again.
- **No changelog section:** the release gets GitHub's generated notes (a link
  to the commits) instead.
- **Fixing a released version:** a tag is never moved or released twice, so
  bump `VERSION` for the fix. To change only a release's notes, edit them on
  its GitHub page and in `docs/CHANGELOG.md`.
- **Pushing a `v*` tag yourself** also works: CI builds, tests and releases
  that tag. The binaries still print the version in `VERSION`, so tag a
  commit where the two match.
- **A new Firebird release:** change the `FB_VERSION` / `FB_BUILD` defaults
  in `scripts/fetch-runtime.sh` (CI uses them), then release as above.
  Databases keep working, and users get a new runtime cache directory.

## Limits

- No Windows arm64 build: Firebird 5 has none.
- Stopping a server ends its clients' connections, on every system; their
  open transactions are rolled back. (On Windows minibird disconnects them
  itself first: Firebird there would otherwise wait for a confirmation nobody
  sees.)
- Only one minibird process owns a database at a time, as with minipg; other
  processes reach it through the server it runs.
- Early software. Firebird itself is mature; the wrapper is new.

What's planned next is in [docs/ROADMAP.md](docs/ROADMAP.md).

## License

minibird is MIT licensed. The embedded Firebird is under the
[Initial Developer's Public License and InterBase Public License](https://firebirdsql.org/en/licensing/)
(license files in the extracted runtime); ICU is under the Unicode license and
libtommath is public domain.
