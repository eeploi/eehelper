# Decisions

Choices made on purpose, and the risks and limits accepted with them, so an audit can tell a choice from a mistake.

## For reviewers and audits

- Read this file first.
- A finding against an entry here is not a bug. Report it as "challenges D-n", with an argument the entry doesn't already answer.
- A rejected audit finding becomes a new entry, so the next audit doesn't raise it again.

## How entries work

- One entry per decision, numbered `D-1`, `D-2` and so on. A number is never reused or renumbered.
- **Kind** is `decision`, `accepted risk` or `known limit`.
- **Decided** gives the date and the pull request. An entry taken from the bash helper that eehelper replaces says so, with its number there.
- **Accepted**, when present, names what a decision costs.
- **Where** names the files the entry shapes, if any, in backticks, never Markdown. The line it shapes carries a comment `// D-n: …`, or `# D-n: …` in a script or YAML file. `internal/repo/decisions_test.go` fails when this file and those comments don't agree.
- A changed decision is a new entry. The old one stays, with **Replaced by** `D-n`.
- No private details: no server names, addresses or business reasons. Only what explains the code.

## D-1: A fixed list of commands, each argument checked

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1. From the bash helper, D-1.
- **What:** eehelper has a fixed list of commands. Each command declares its arguments. Each argument must match its pattern as a whole and is at most 255 bytes. An unknown command, a wrong number of arguments or an argument that doesn't match prints the usage and exits 64. The command never runs.
- **Why:** every line that runs as root can be read here. The caller gets only what the list allows.
- **Where:** `internal/cli/cli.go`

## D-2: A fixed environment

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1. From the bash helper, D-3.
- **What:** the first thing `main` does is clear the environment. Then it sets `PATH=/usr/sbin:/usr/bin:/sbin:/bin`, `HOME=/root`, `TMPDIR=/tmp`, `LC_ALL=C` and the umask `022`, and it moves to `/`. Nothing else is kept.
- **Why:** nothing the caller sets in its environment changes what root runs.
- **Accepted:** the caller's resource limits (`ulimit`) still count, because sudo keeps most of them. To settle before the first command that changes the server.
- **Where:** `internal/environ/environ.go`, `cmd/eehelper/main.go`

## D-3: The Go runtime's settings are fixed in the source

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1
- **What:** `GODEBUG` comes from `//go:debug` lines in `main`: `tarinsecurepath=0` and `zipinsecurepath=0`, the rest as Go's defaults for the `go` line. Clearing the environment drops a caller's `GODEBUG`. The runtime reads `GOGC`, `GOMEMLIMIT` and `GOMAXPROCS` before `main` runs, so `main` sets them back to the defaults.
- **Why:** some `GODEBUG` settings weaken checks, such as archive paths with `..`. They must not depend on the caller.
- **Accepted:** the runtime reads `GOTRACEBACK` and some `GODEBUG` settings (traces, `sbrk`, `cpu.*`, `fips140`) once at start. The program can't undo them. Most change only what it prints or how it uses memory; `fips140` limits which crypto may run. sudo's default `env_reset` drops them before the program starts.
- **Where:** `cmd/eehelper/main.go`, `internal/environ/environ.go`

## D-4: Three exit codes, picked in main

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1
- **What:** eehelper exits 0 when done, 1 when it failed and 64 on wrong usage. A command returns its error to `main`, and only `main` picks the exit code. A panic is caught: one line on stderr, exit 1. Every error is one line of printable text.
- **Why:** the app reads the exit code. Go's own exit for a panic, 2 with a stack trace, would add a fourth code and print anything. An error that returns lets deferred cleanup run, where an exit would skip it.
- **Where:** `cmd/eehelper/main.go`

## D-5: version tells what was built

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1
- **What:** `eehelper version` prints three lines: `version <x.y.z>`, `commit <git commit>` and `go <Go version>`. `bin/build` sets the first two. A plain `go build` prints `dev` and `unknown`.
- **Why:** with the commit and the Go version, anyone can rebuild the binary and compare its SHA-256 (D-8).
- **Where:** `internal/cli/cli.go`

## D-6: Our own signature check, and two modules

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1
- **What:** signatures are checked by our own code in `internal/minisign`, about 100 lines, not by the minisign tool or a library. The only modules are `golang.org/x/crypto` (BLAKE2b) and `golang.org/x/sys`, which BLAKE2b uses. Both are from the Go team and vendored. CI checks that `vendor/` is exactly what `go.sum` names. Any other module needs a decision first.
- **Why:** no tool output to parse, and little outside code to audit. Vendoring puts every line that is built in this repo.
- **Where:** `go.mod`, `internal/minisign/minisign.go`, `.github/workflows/ci.yml`

## D-7: Prehashed signatures only

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1. From the bash helper, D-13.
- **What:** only a prehashed minisign signature (`ED`, Ed25519 over the file's BLAKE2b-512 hash) is accepted. A legacy one (`Ed`) is refused. The key must be the Ed25519 key with the signature's key ID. The trusted comment's signature is checked too. A signature file must be minisign's four lines, each ending in a newline, at most 4 KB.
- **Why:** one signature format everywhere. An unchecked trusted comment could be changed by anyone.
- **Where:** `internal/minisign/minisign.go`

## D-8: One build command, the same SHA-256

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1
- **What:** `bin/build amd64|arm64` builds the binary: the Go of the `toolchain` line, `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false`, an empty `GOFLAGS` and fixed `-ldflags` with the version from `VERSION` and the commit. Only `PATH` and `HOME` come from the caller. A tree with changes git doesn't have gets `-dirty` after the commit. CI builds every commit twice, in different folders, and fails when the SHA-256s differ.
- **Why:** anyone can rebuild a release from its commit and get the signed SHA-256.
- **Accepted:** `-dirty` catches changes made by accident, not code hidden from git on purpose (a nested repo, a symlink). Whoever runs the build can change it anyway. The check that counts is CI's build of the commit.
- **Where:** `bin/build`, `go.mod`, `.github/workflows/ci.yml`

## D-9: CI can only read, and its actions are pinned

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1
- **What:** CI runs on every pull request and on `main`, on amd64 and arm64 runners. Its token can only read. Every action is pinned by commit SHA. One last job, `test`, passes only when every other job passed.
- **Why:** a pull request can't change the repo through CI, and a moved tag can't change what an action runs. One check is enough to require.
- **Where:** `.github/workflows/ci.yml`

## D-10: The changelog has no dates

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1. From the bash helper, D-34.
- **What:** `CHANGELOG.md` starts with `## Unreleased`. Each release gets a heading `## <version>`, never a date. A release's date is its GitHub release and tag. A pull request adds its line under Unreleased. A test checks the headings.
- **Why:** one date, in one place.
- **Where:** `internal/repo/changelog_test.go`
