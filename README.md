# minibird

Firebird SQL as a single executable. One static binary, no install, no
system service: a `.fbdb` directory is the database.

```bash
minibird app.fbdb                     # SQL shell (creates the database)
minibird run app.fbdb -- npm start    # start a server, run your app, stop it
minibird serve app.fbdb               # server on 127.0.0.1 until Ctrl-C
```

Inspired by [minipg](https://progrium.github.io/minipg/) (PostgreSQL as a
single executable). Firebird makes this simpler: its engine runs **embedded**
in the client tools, so most commands open the database file directly and
need no server or virtual machine at all.

## Download

| platform | binary |
|---|---|
| Linux x86-64 (glibc 2.35+) | `minibird-linux-x64` |
| Linux arm64 (glibc 2.35+) | `minibird-linux-arm64` |
| macOS Apple Silicon (11+) | `minibird-macos-arm64` |
| macOS Intel (11+) | `minibird-macos-x64` |
| Windows x64 (10+) | `minibird-windows-x64.exe` |

From the [releases](https://github.com/mariuz/minibird/releases). On macOS,
a binary downloaded with a browser is quarantined: run
`xattr -d com.apple.quarantine minibird-macos-*` once (it isn't notarized).

## How it works

- The binary embeds the official Firebird 5.0.3 release for its platform,
  trimmed to the server, the tools and their plugins: 17 to 21 MB,
  zstd-compressed. The Linux release expects libtommath and ICU from the
  system, so those are bundled too; the macOS and Windows releases bring
  their own.
- On first use it is extracted to the user cache directory
  (`~/.cache/minibird/`, `~/Library/Caches/minibird/`,
  `%LocalAppData%\minibird\`; `MINIBIRD_CACHE` overrides this), one
  directory per Firebird runtime. Later runs reuse it.
- A database directory holds:

  | file | |
  |---|---|
  | `minibird.json` | user, generated password, fixed port (0 = any free port) |
  | `data.fdb` | the database (UTF8) |
  | `security5.fdb` | this database's own users |
  | `firebird.conf` | your Firebird settings, included by the generated config |
  | `run/` | runtime state: generated `FIREBIRD` root, locks, server log |

- Each `.fbdb` has a process lock. Its holder either opens `data.fdb`
  embedded (`sql`, `schema`, `backup`, `tool`, ...) or runs the server
  (`serve`, `run`). While a server runs, the other commands connect to it
  over TCP instead.
- The server is Firebird SuperServer bound to `127.0.0.1`, with SRP
  authentication against the database's own `security5.fdb`. It stops when
  `minibird` exits. If `minibird` is killed, the server goes with it on Linux
  (parent-death signal) and Windows (job object); on macOS the next
  `minibird` command on that database stops it.
- `run/root` is the database's `FIREBIRD` directory: its own `firebird.conf`
  and `databases.conf`, with links to the runtime (symbolic links; on Windows
  junctions and copies, which need no administrator rights). On Windows each
  server also gets its own `IpcName` / `RemotePipeName`, so it doesn't clash
  with other servers or an installed Firebird.
- Stopped databases are plain directories: copy, move or archive them.
  `minibird.json` contains the password, so treat the directory as a secret.

## Commands

```
minibird <db.fbdb> [isql options]        open an SQL shell (creates the database)
minibird init <db.fbdb>                  create a database
minibird serve [--port N] <db.fbdb>      run a server on 127.0.0.1 until Ctrl-C
minibird run [--port N] <db.fbdb> -- <command> [args]
minibird sql <db.fbdb> [isql options]    open an SQL shell
minibird schema <db.fbdb>                print the database's DDL (isql -x)
minibird backup <db.fbdb> <file.fbk>     back up with gbak
minibird restore [--replace] <file.fbk> <db.fbdb>
minibird tool <db.fbdb> <program> [args] gbak, gfix, gstat, nbackup, isql,
                                        fbsvcmgr, fbtracemgr; "@db" = the database
minibird status <db.fbdb>
minibird version
```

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
(`FB_VERSION=5.0.3 FB_BUILD=1683` by default). CI builds and tests each
target on its own runner (Linux inside Ubuntu 22.04, so the binaries need glibc
2.35 or newer: Ubuntu 22.04+, Debian 12+, RHEL 10+). A push to `main` whose
`VERSION` is not tagged yet creates the tag `v<VERSION>` and a release with
all five binaries.

## Limits

- No Windows arm64 build: Firebird 5 has none.
- On Windows the server is stopped with Ctrl-Break and, if it is still running
  after 5 s, ended. Firebird's on-disk format survives that, but a long
  transaction is rolled back.
- Only one minibird process owns a database at a time, as with minipg; other
  processes reach it through the server it runs.
- Early software. Firebird itself is mature; the wrapper is new.

## License

minibird is MIT licensed. The embedded Firebird is under the
[Initial Developer's Public License and InterBase Public License](https://firebirdsql.org/en/licensing/)
(license files in the extracted runtime); ICU is under the Unicode license and
libtommath is public domain.
