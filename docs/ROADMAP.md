# Roadmap

What's planned for minibird, and what's done. Released changes are in
[CHANGELOG.md](CHANGELOG.md).

## Open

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
| `livecheck` in the Homebrew formula | unreleased (formula only) |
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
