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

## How it works

- The binary embeds the official Firebird release for Linux (5.0.3), trimmed
  to the server, the tools and their plugins, plus the libraries the release
  expects from the system (libtommath, ICU): about 21 MB, zstd-compressed.
- On first use it is extracted to `~/.cache/minibird/<version>-<hash>/`
  (`MINIBIRD_CACHE` overrides this). Later runs reuse it.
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
  `minibird` exits, even if `minibird` is killed.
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
| `MINIBIRD_CLIENT_LIB` | the bundled `libfbclient.so.2`, for drivers that load one |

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

Linux, Go 1.24+, curl, and the system's `libtommath1` and ICU (`libicu*`)
packages, which are copied into the runtime:

```bash
make build            # downloads Firebird, packs the runtime, builds ./minibird
make test             # end-to-end test (tests/e2e.sh)
make build ARCH=arm64 # on an arm64 machine
```

`FB_VERSION` / `FB_BUILD` select another Firebird release
(`FB_VERSION=5.0.3 FB_BUILD=1683` by default). CI builds inside Ubuntu 22.04 so
the binary runs on glibc 2.35 or newer (Ubuntu 22.04+, Debian 12+, RHEL 10+);
a push to `main` whose `VERSION` is not
tagged yet creates the tag `v<VERSION>` and a release with both binaries.

## Limits

- Linux x86-64 and arm64 only (Firebird's macOS and Windows packages are laid
  out differently; contributions welcome).
- Only one minibird process owns a database at a time, as with minipg; other
  processes reach it through the server it runs.
- Early software. Firebird itself is mature; the wrapper is new.

## License

minibird is MIT licensed. The embedded Firebird is under the
[Initial Developer's Public License and InterBase Public License](https://firebirdsql.org/en/licensing/)
(`IDPLicense.txt`, `IPLicense.txt` in the extracted runtime); ICU is under
the Unicode license and libtommath is public domain.
