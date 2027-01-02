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
- **Where:** `internal/cli/cli.go`, `internal/argtype/argtype.go`

## D-2: A fixed environment

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1; `SUDO_USER` in PR #2; resource limits in PR #3; `nproc` and `sigpending` in the review round. From the bash helper, D-3.
- **What:** the first thing `main` does is read `SUDO_USER`, kept only for the caller check and the log (D-12, D-16). Then it clears the environment. Then it sets `PATH=/usr/sbin:/usr/bin:/sbin:/bin`, `HOME=/root`, `TMPDIR=/tmp`, `LC_ALL=C` and the umask `022`, and it moves to `/`. Nothing else is kept. After the checks (D-12), every resource limit gets a fixed value, before the log line and the command. The programs a command starts get the same. The values are what Linux and systemd give a service: `core` 0, so no core files; `stack` 8 MiB soft, no hard limit; `nofile` 1024 soft, 524288 hard; `memlock` 8 MiB; `msgqueue` 819200 bytes; `nice` and `rtprio` 0. `nproc` and `sigpending` get the kernel's own default, half of `/proc/sys/kernel/threads-max`, read at each call. All others are unlimited: `cpu`, `fsize`, `data`, `rss`, `as`, `locks`, `rttime`. If one can't be set, the command doesn't run: exit 1. CI runs the limits test as root.
- **Why:** nothing the caller sets in its environment changes what root runs. sudo keeps most of the caller's limits. A low one could stop a command halfway, or keep its log line out. `nproc` and `sigpending` are never unlimited: a site user's `run-as` script keeps them, and must not starve the other sites. Root isn't held to `nproc`.
- **Where:** `internal/environ/environ.go`, `cmd/eehelper/main.go`, `internal/limits/limits_linux.go`, `internal/gate/gate.go`, `.github/workflows/ci.yml`

## D-3: The Go runtime's settings are fixed in the source

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1
- **What:** `GODEBUG` comes from `//go:debug` lines in `main`: `tarinsecurepath=0` and `zipinsecurepath=0`, the rest as Go's defaults for the `go` line. Clearing the environment drops a caller's `GODEBUG`. The runtime reads `GOGC`, `GOMEMLIMIT` and `GOMAXPROCS` before `main` runs, so `main` sets them back to the defaults.
- **Why:** some `GODEBUG` settings weaken checks, such as archive paths with `..`. They must not depend on the caller.
- **Accepted:** the runtime reads `GOTRACEBACK` and some `GODEBUG` settings (traces, `sbrk`, `cpu.*`, `fips140`) once at start. The program can't undo them. Most change only what it prints or how it uses memory; `fips140` limits which crypto may run. sudo's default `env_reset` drops them before the program starts.
- **Where:** `cmd/eehelper/main.go`, `internal/environ/environ.go`

## D-4: Three exit codes, picked in main

- **Kind:** decision
- **Decided:** 2027-01-01, PR #1; refusals in PR #2, from the bash helper, where a refusal exits 64; a command's own refusals in PR #4.
- **What:** eehelper exits 0 when done, 1 when it failed and 64 on wrong usage. A refusal before the command runs (D-12) exits 64 too, with one line and no usage: nothing ran. A command refuses the same way when one of its own checks fails before it changed anything. Exit 1 is a failure: a program that failed, or an error once the command started to change something. A command returns its error to `main`, and only `main` picks the exit code. A panic is caught: one line on stderr, exit 1. Every error is one line of printable text.
- **Why:** the app reads the exit code. Go's own exit for a panic, 2 with a stack trace, would add a fourth code and print anything. An error that returns lets deferred cleanup run, where an exit would skip it.
- **Where:** `cmd/eehelper/main.go`, `internal/siteuser/siteuser.go`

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
- **Where:** `go.mod`, `internal/minisign/minisign.go`, `.github/workflows/ci.yml`, `internal/repo/imports_test.go`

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

## D-11: version and --help are for anyone, before every check

- **Kind:** decision
- **Decided:** 2027-01-01, PR #2. From the bash helper, D-48.
- **What:** `eehelper version` and `eehelper --help` run for any user, with or without sudo. They come before every other check, read no config and go to no log. An argument after them is a wrong call. Only a command the list marks `Open` runs like this, and a test holds that to `version`.
- **Why:** which helper is installed, and what it takes, needs no root. Both read nothing and change nothing.
- **Where:** `internal/cli/cli.go`

## D-12: Only the deploy user, through sudo

- **Kind:** decision
- **Decided:** 2027-01-01, PR #2. From the bash helper, D-2 and D-48.
- **What:** every other call passes these steps, in this order. A caller that isn't root is refused: "runs only through sudo, as the deploy user". Only then is the config read (D-13, D-14); a missing one is refused. `SUDO_USER` must be the config's `DEPLOY_USER`, so root without sudo is refused too. Then the arguments are checked (D-1). Then the resource limits are set (D-2). Then the call is logged (D-16), and the command runs. A refusal exits 64 (D-4).
- **Why:** one caller, one sudo rule. A caller that isn't root never came through the sudo rule.
- **Accepted:** the check trusts `SUDO_USER`. The sudo rule keeps sudo's default `env_reset` and lets the caller set no variable, so the caller can't change it. A rule that did would let any name through.
- **Where:** `internal/cli/cli.go`, `internal/gate/gate.go`

## D-13: Root reads only files root alone can change

- **Kind:** decision
- **Decided:** 2027-01-01, PR #2. From the bash helper, D-4. Site users' folders in PR #4.
- **What:** root reads the config, and every later file, through one function in `internal/trust`. The folder and the file must be owned by the effective user, no link, and not writable by group or others. The folder is opened with `os.Root`. The checks run on the opened folder and file, so a swap between the check and the read is refused. The folder's path must be absolute and clean, and the file's name is one name, no path. A folder a site user owns is opened the same way: no link, and the one that was checked. Its owner and mode are the command's to check.
- **Why:** a file another user can change would let that user steer root.
- **Where:** `internal/trust/trust.go`

## D-14: The config is parsed, never run

- **Kind:** decision
- **Decided:** 2027-01-01, PR #2. From the bash helper, D-5.
- **What:** the config is `/etc/eehelper/eehelper.conf`, at most 4 KB, read line by line. It holds `DEPLOY_USER=<name>` exactly once, a user name (D-17) that isn't `root`. Empty lines and lines that start with `#` are skipped. Any other line is refused. There is no default: the setup writes the config.
- **Why:** a parsed file gives only the values it may give. The deploy user's name comes from the server, not from the code.
- **Where:** `internal/config/config.go`

## D-15: Files are written whole

- **Kind:** decision
- **Decided:** 2027-01-01, PR #2; links in PR #6; private files in PR #7
- **What:** one function writes a file in a trusted folder (D-13), through `os.Root`. It writes a temp file in the same folder, sets the mode, gives it to the effective user and syncs it. The temp file is 600 before the data goes in, so a private file is private from its first byte. Then it renames it over the target. A target that is there must be a regular file: a link, a folder or anything else is refused. A mode above 755 is refused. After a failure no temp file stays. A link is made the same way: under a temp name, then renamed over the target, which must be a link or missing.
- **Why:** a reader sees the old file or the new one, never half of one. A link can't send root's write somewhere else.
- **Accepted:** a crash between the create and the rename can leave a temp file, `.<name>.tmp-<random>`.
- **Where:** `internal/trust/trust.go`

## D-16: Every call goes to the system log, never stdin

- **Kind:** decision
- **Decided:** 2027-01-01, PR #2. From the bash helper, D-11.
- **What:** a call that passed its checks (D-12) logs one line before its command runs, tag `eehelper`: `<caller>: <command> <arguments>`. Only the checked arguments, never stdin. A refused call, version and --help log nothing.
- **Why:** a record of what root did, without secrets. The checked arguments hold none.
- **Accepted:** if the system log can't be reached, the call goes on, as in the bash helper. The line doesn't say how the command ended.
- **Where:** `internal/gate/gate.go`

## D-17: The argument types the commands share

- **Kind:** decision
- **Decided:** 2027-01-01, PR #2. The patterns are the bash helper's. Worker name, path and processes in PR #9.
- **What:** the types live in `internal/argtype`, each a pattern the whole value must match and a length cap. Domain: at least two labels of `a-z`, `0-9` and inner `-`, each at most 63 bytes, the whole at most 253. Site user: `[a-z][a-z0-9_]{0,31}` with an `_` after the first letter. PHP version: `[0-9]\.[0-9]`. User name, for the deploy user and `SUDO_USER`: `[a-z][a-z0-9_-]{1,31}`. Worker name: `[a-z0-9][a-z0-9-]*`, at most 63 bytes. Path: absolute, its parts made of `A-Z`, `a-z`, `0-9`, `.`, `_` and `-`, none empty, `.` or `..`. Processes: 1 to 32. A fuzz test holds each type to a plain check of its rule. The names a site user may not have beyond the pattern are in D-22.
- **Why:** one place to read and audit. A command can't loosen a type for itself.
- **Where:** `internal/argtype/argtype.go`

## D-18: The checks take their inputs as values

- **Kind:** decision
- **Decided:** 2027-01-01, PR #2; the runner in PR #3; the system's files and folders in PR #4
- **What:** the binary has no test or dry-run switch. The checks take the effective user, the config's owner, `SUDO_USER`, the config folder, the log and the resource limits as values. A command gets the runner for its programs (D-19) the same way, and the files and folders of the system it reads, such as `/etc/passwd`. `main` passes the real ones; the config's owner is the effective user. Tests pass their own, and see what would run without running it.
- **Why:** nothing a caller sets can switch a check off. The bash helper read its dry run from the environment (its D-12), which `main` now clears (D-2).
- **Where:** `internal/gate/gate.go`, `cmd/eehelper/main.go`, `internal/cmdenv/cmdenv.go`

## D-19: Programs run one way

- **Kind:** decision
- **Decided:** 2027-01-01, PR #3; the options in PR #4
- **What:** a command starts a program only through `internal/program`. It gives an absolute, clean path and a fixed list of arguments, with no shell. The program gets the environment of D-2, starts in `/` and has no stdin, unless the command passes one. Its stdout and stderr come back together, in order, at most 1 MiB. More stops the program, and the call fails. After 60 seconds the program and its process group are killed. When it has ended, its output may stay open 5 seconds at most (`WaitDelay`); then the call fails. A failure names the program and how it ended. A command may pass options, each changing only what it names: a folder it holds open to start in, its own stdout and stderr to get the output straight and uncapped, another time limit, and a session of its own. The child changes to the open folder through `/proc/self/fd/<n>`, never through the folder's path. A session of its own is also a process group of its own, so the time limit still kills the group.
- **Why:** one place shows what root starts, and how. A shell would read its own files and split the arguments again. A program that hangs, prints without end or leaves a child holding its output can't hang the call.
- **Accepted:** only the time limit kills the process group, and a child that left the group survives it. A child still running when the program ended on its own runs on. The programs are fixed in the code, so the caller can't pick one that leaves a child. A program whose output stayed open counts as failed, even when it exited 0.
- **Where:** `internal/program/program.go`, `internal/repo/imports_test.go`

## D-20: nginx-test and nginx-reload

- **Kind:** decision
- **Decided:** 2027-01-01, PR #3. From the bash helper's `nginx-test` and `nginx-reload`.
- **What:** `nginx-test` runs `/usr/sbin/nginx -t`. `nginx-reload` runs `/usr/bin/systemctl reload nginx`. Both take no argument. Both print what the program printed, on stdout, also when it fails. A program that fails gives exit 1.
- **Why:** `nginx -t` is the gate before every reload. systemd runs nginx, so the reload goes through it. The bash helper called `service`, a shell script around `systemctl`.
- **Where:** `internal/nginx/nginx.go`

## D-21: The site list

- **Kind:** decision
- **Decided:** 2027-01-01, PR #4. From the bash helper's site registry. `VHOST` in PR #6. `POOL` in PR #8. `SCHEDULER` in PR #10.
- **What:** root keeps one file per site user, `/etc/eehelper/sites/<user>`, mode 644. The folder is 755 and made when missing. Both are read and written through `internal/trust` (D-13, D-15). A file holds `KEY=value` lines, parsed like the config (D-14). `DOMAIN` (a domain, D-17) and `HOME` (`/srv/sites/<user>`) are each there once. `VHOST`, once `vhost-write` wrote the vhost, is there once too, and must be `/etc/nginx/sites-available/<domain>` of its `DOMAIN` (D-27). `POOL`, once `php-pool-write` wrote the pool, is there once too, and must be `/etc/php/<version>/fpm/pool.d/<user>.conf` of its own user, with a PHP version (D-35). `SCHEDULER`, once `scheduler-write` wrote the cron file, is there once too, and must be `/etc/cron.d/site-<user>` of its own user (D-43). Later commands add their own keys. Any other line is refused. A name in the folder that starts with `.` is skipped: the lock and temp files. Any other name must be a site user's, with a file that reads, or every command that reads the list refuses. A writer holds a lock on `.lock` in the folder, from its domain check until its change is done.
- **Why:** the list says which site users were made, and for which domain. Two calls at once can't list one domain twice. Only root writes the folder, so a file that doesn't read is damage: a guess would be worse than a stop.
- **Where:** `internal/sites/sites.go`, `internal/siteuser/create.go`

## D-22: One Linux user per site, named with an _, in no other group

- **Kind:** decision
- **Decided:** 2027-01-01, PR #4. From the bash helper, D-24.
- **What:** a site user's name is a site user name (D-17). Its `_` rule keeps out every standard user and group, so the bash helper's list of reserved names doesn't return. The deploy user and nginx's user and group may have an `_`, so they are refused by name. nginx's come from the one line that starts with `user` in `/etc/nginx/nginx.conf`, `www-data` without one. A second such line, one that doesn't read as `user <name> [<group>];`, and `root` are refused. A site user is listed in the site list (D-21), has uid 1000 or higher, home `/srv/sites/<user>` and its own group as its group. It is in no other group: none lists it and none has its group id. No other user has its user id, or its group as primary group or as member. These come from `/etc/passwd` and `/etc/group`, parsed. Comments and empty lines are skipped. Every other line needs all its fields and numeric ids, and no name may come twice. A group member that is empty or has a space in it is refused, since glibc skips the space. All three files are read through `internal/trust`. A check that fails is a refusal (D-4).
- **Why:** a site user reaches only its own site, and `run-as` never reaches a user with more rights. Parsing the files reads only what they say, with no program output to read.
- **Accepted:** nginx's `user` line must stand on its own line in `nginx.conf`. One after another directive on the same line, or in an included file, isn't seen. Users and groups that come from another source than `/etc/passwd` and `/etc/group`, such as systemd's user records, aren't seen either.
- **Where:** `internal/siteuser/siteuser.go`, `internal/accounts/accounts.go`, `internal/nginx/user.go`

## D-23: site-user-create

- **Kind:** decision
- **Decided:** 2027-01-01, PR #4. From the bash helper's `site-user-create`.
- **What:** `site-user-create <user> <domain>` makes the site user for a domain. Every check comes first, and refuses. The name must pass D-22, `/usr/bin/setfacl` must be there and nginx's user must exist. Under the list's lock, the domain may not be listed for another user. A user already listed must be listed for this domain. One with its account prints "exists" and changes nothing. A user, group or home of that name that isn't listed is refused. Then the list file, then `/usr/sbin/useradd --home-dir /srv/sites/<user> --create-home --user-group --shell /usr/sbin/nologin <user>`, still under the lock. If `useradd` fails, a list file this call wrote is removed. Then the account is checked again. The home gets mode 750, on the folder opened, no link. Then `setfacl -m u:<nginx user>:x /srv/sites/<user>`. `/srv/sites` is root's, 755, made when missing.
- **Why:** a call that stopped before `useradd` leaves a list file without an account, and the next call finishes it. The home is closed to other site users, and nginx may only pass through it. The setup installs `acl`, so the bash helper's install of the package here doesn't return.
- **Accepted:** a call that fails after `useradd`, at the mode or the ACL, isn't repaired by a second call: that one prints "exists". The list folder, its lock file and `/srv/sites` are made also for a call that is then refused.
- **Where:** `internal/siteuser/create.go`

## D-24: run-as

- **Kind:** decision
- **Decided:** 2027-01-01, PR #4. From the bash helper's `run-as`.
- **What:** `run-as <user>` runs the script on stdin as a site user (D-22): `/usr/sbin/runuser -u <user> -- /usr/bin/env -i HOME=/srv/sites/<user> USER=<user> LOGNAME=<user> PATH=/usr/local/bin:/usr/bin:/bin LANG=C.UTF-8 /bin/bash -s`, from `/`, in a session of its own. stdin, stdout and stderr pass straight through, uncapped (D-19). A terminal on any of them is refused. The time limit is one hour. A script that fails gives exit 1, with its exit status in the error line. The script is never logged (D-16).
- **Why:** the site's code runs as the site's user, never as root or the deploy user. With no terminal and a new session, the script can't reach the caller's terminal. The runner starts the session, not the `setsid` program: that forks when it leads a process group, and the time limit would then miss the script. A deploy can take longer than the runner's minute.
- **Accepted:** a script that starts a session or process group of its own escapes the time limit's kill, as in D-19. It still runs only as the site user.
- **Where:** `internal/siteuser/runas.go`

## D-25: releases-own walks once and leaves hard links alone

- **Kind:** decision
- **Decided:** 2027-01-01, PR #4. From the bash helper, D-10.
- **What:** `releases-own <user>` gives a site's releases back to its site user (D-22). It runs only when `/proc/sys/fs/protected_hardlinks` is 1. The home, the site folder `/srv/sites/<user>/<domain>` and its `releases` folder must be real folders, no links. Each is opened as it was checked (D-13). `find` starts in the site folder held open (D-19): `/usr/bin/find releases -depth ( -user root -o -user <deploy user> ) ( -type d -o -links 1 ( -type f -o -type l ) ) -execdir /usr/bin/chown -h <user>: -- {} +`. Its time limit is 10 minutes.
- **Why:** the site user owns its home and all in it, and could swap a folder for a link. `find` starts in the folder that was checked, whatever its path names by then. `chown` runs from each file's own folder and changes a link itself, never what it points to. A hard link could lead to a file of root's elsewhere, so only single-link files and links change, and only with the kernel's hard link protection on. A device, fifo or socket never changes. A release can hold tens of thousands of folders, more than the runner's minute allows.
- **Accepted:** a few seconds per deploy, with one `chown` per folder that has files to hand back. A hard-linked file in a release stays with root or the deploy user. `find` looks up `releases` by name when it starts. If the site user swapped it for a link by then, `find` doesn't follow it, and the link is the site user's own.
- **Where:** `internal/siteuser/releases.go`

## D-26: Where a vhost lives

- **Kind:** decision
- **Decided:** 2027-01-02, PR #6. From the bash helper's vhost commands. Its Accepted line in PR #7, with the certificate commands.
- **What:** a site's vhost is always `/etc/nginx/sites-available/<domain>`. The link `/etc/nginx/sites-enabled/<domain>` points to it, by its absolute path. `/etc/nginx` and both folders must be trusted folders (D-13), and every file goes through `internal/trust`. A `sites-enabled` entry for the domain that isn't that link is refused: a regular file, a folder or a link to anywhere else. Every vhost command takes only a domain on the site list (D-21). It holds the list's lock from that check until its change is done. None of them tests or reloads nginx: the app calls `nginx-test` and `nginx-reload` after them (D-20).
- **Why:** eehelper writes only its own vhost, from its own text (D-27), so it needs no nginx parser. The bash helper's checks of a vhost someone else wrote (its D-6, D-8 and D-9) don't return. The lock keeps `vhost-enable` from linking a vhost that `vhost-remove` takes away at the same time.
- **Accepted:** the vhost names `fastcgi_params` in `/etc/nginx`, and the vhost commands don't check it. The certificate and key it names are the certificate commands' (D-31).
- **Where:** `internal/vhost/vhost.go`, `internal/siteuser/siteuser.go`, `internal/nginx/nginx.go`

## D-27: vhost-write writes its own text

- **Kind:** decision
- **Decided:** 2027-01-02, PR #6. From the bash helper's `vhost-write`.
- **What:** `vhost-write <domain> <user> <php-version>` writes the vhost whole (D-15), mode 644, from the one text in the code. The only values in it are the checked domain, site user and PHP version (D-17). The domain must be the one listed for that site user (D-22). The site list then gets `VHOST` (D-21). Port 80 redirects to `https://<domain>`, never to the host the client sent. Port 443 has SSL and HTTP/2, on IPv4 and IPv6. The root is `/srv/sites/<user>/<domain>/current/public`, with `disable_symlinks if_not_owner from=/srv/sites/<user>`. The certificate and key are `/etc/nginx/ssl/<domain>.crt` and `.key`. The logs are `/var/log/nginx/<domain>-access.log` and `-error.log`. PHP goes to `/run/php/php<version>-fpm-<user>.sock`. The first line says eehelper wrote the file and it must not be edited.
- **Why:** nginx's root process reads the vhost. No text from the caller reaches it, only three values whose types hold no character nginx reads as more than a name. A domain listed for another site user can't get this user's vhost.
- **Where:** `internal/vhost/vhost.go`, `internal/vhost/text.go`

## D-28: Only index.php runs

- **Kind:** decision
- **Decided:** 2027-01-02, PR #6. From the bash helper, D-49.
- **What:** the vhost hands only `index.php` to PHP-FPM, with Laravel's own block: `location ~ ^/index\.php(/|$)`, with `X-Powered-By` hidden. That block comes first, as nginx takes the first regex location that matches. Every other address that ends in `.php` answers 404. Dot files are denied, except `.well-known`.
- **Why:** with `location ~ \.php$`, every `.php` file under `public/` would run as the site user, such as an upload an app keeps under its client's file name. A Laravel app needs only its front controller.
- **Accepted:** an app with a second PHP entry file next to `index.php` doesn't work.
- **Where:** `internal/vhost/text.go`

## D-29: nginx's log folder stays root's alone

- **Kind:** decision
- **Decided:** 2027-01-02, PR #6. From the bash helper, D-7.
- **What:** `vhost-write` and `vhost-enable` refuse when `/var/log/nginx` isn't a trusted folder (D-13). A folder nginx's user owns is refused too, also when nobody else can write to it. CI tests that as root. The vhost's two logs in it must be regular files, or not there yet.
- **Why:** nginx's root process opens the vhost's logs. Whoever owns the folder could swap a log for a link, and root would write where it points on the next reload (CVE-2016-1247).
- **Where:** `internal/vhost/vhost.go`, `.github/workflows/ci.yml`

## D-30: vhost-enable, vhost-disable and vhost-remove

- **Kind:** decision
- **Decided:** 2027-01-02, PR #6. From the bash helper's commands of the same names.
- **What:** `vhost-enable <domain>` refuses when the site list has no `VHOST` for the domain, or the vhost file isn't there, or isn't a trusted file (D-13). So it links only a vhost `vhost-write` wrote. It makes the link under a temp name and renames it into place (D-15); a link that is there changes nothing. `vhost-disable <domain>` takes away only the link; without one it changes nothing. `vhost-remove <domain>` runs every check first. Then it takes away the link, then the file, then `VHOST` from the site list.
- **Why:** nginx never reads a link that is half there. A refused call changes nothing.
- **Where:** `internal/vhost/vhost.go`

## D-31: Where a certificate lives

- **Kind:** decision
- **Decided:** 2027-01-02, PR #7. From the bash helper's certificate commands.
- **What:** a site's key is `/etc/nginx/ssl/<domain>.key` and its certificate `/etc/nginx/ssl/<domain>.crt`, the two files its vhost names (D-27). `/etc/nginx` and `/etc/nginx/ssl` must be trusted folders (D-13). `ssl-csr` makes `/etc/nginx/ssl` when it is missing, mode 755. Every file goes through `internal/trust`. Every certificate command takes only a domain on the site list (D-21), and holds the list's lock from that check until its change is done (D-26). None of them tests or reloads nginx: the app calls `vhost-enable`, `nginx-test` and `nginx-reload` after `ssl-write`.
- **Why:** nginx's root process reads both files, so only root may change them or their folder. eehelper makes each site's key itself. The bash helper's name prefix for certificates and its `vhost-set-cert` were for certificates made elsewhere, so they don't return.
- **Where:** `internal/cert/cert.go`

## D-32: ssl-csr makes the key in Go, once

- **Kind:** decision
- **Decided:** 2027-01-02, PR #7. From the bash helper's `ssl-csr`.
- **What:** `ssl-csr <domain>` makes the domain's key when there is none: ECDSA P-256, as PKCS#8 PEM, written whole (D-15), mode 600. The temp file is 600 before the key goes in. A key that is there is kept. It must be a trusted file (D-13), mode 600, holding one P-256 key exactly as `ssl-csr` writes it; anything else is refused. Then it prints a certificate request for that key, with the subject `CN=<domain>`, as one PEM block on stdout, and nothing else. The key and the request are made with Go's `crypto/ecdsa` and `crypto/x509`, not with `openssl`.
- **Why:** the app sends the request to its certificate authority and gets the certificate back, so the key never leaves the server. No one but root can read it, at any moment. A second call gives a request for the same key. Go makes the key inside eehelper: one program less that runs as root, and no output to read.
- **Where:** `internal/cert/cert.go`

## D-33: ssl-write takes one certificate, for that key and that domain

- **Kind:** decision
- **Decided:** 2027-01-02, PR #7. From the bash helper's `ssl-write`.
- **What:** `ssl-write <domain>` reads the certificate on stdin, at most 64 KiB, before it takes the lock. It must be exactly one PEM `CERTIFICATE` block, its base64 in lines of at most 76 characters, with nothing around it but line breaks, each LF or CRLF. It must read as one X.509 certificate. Its public key must be the domain's key. Its names must cover the domain, as Go's `VerifyHostname` checks: a DNS name, a wildcard one too, never the subject's CN. Without a key it is refused: `ssl-csr` first. A certificate file that is there must be a regular file. The certificate is written whole (D-15), mode 644, as Go encodes it. stdin is never logged (D-16), and a refusal never prints it.
- **Why:** nginx serves the file as the site's certificate. Only a certificate for the key on the server and for its own domain gets there: not another domain's, not a key, not a second block. Reading stdin before the lock keeps a slow caller from holding up other calls.
- **Accepted:** the certificate's dates and issuer aren't checked, and nginx serves an expired one too. A chain of more than one certificate is refused, so a certificate authority whose certificates need a chain doesn't work yet.
- **Where:** `internal/cert/cert.go`

## D-34: ssl-remove, never while the vhost is enabled

- **Kind:** decision
- **Decided:** 2027-01-02, PR #7. From the bash helper's `ssl-remove`.
- **What:** `ssl-remove <domain>` is refused while `sites-enabled` has the domain's link, and when its entry there is anything else (D-26). The certificate and the key must each be a regular file or missing. Every check comes first. Then it takes away the certificate, then the key. When neither is there, or `/etc/nginx/ssl` isn't, nothing changes.
- **Why:** nginx's next test would fail on an enabled vhost without its certificate, and no site could be reloaded. A call that stops halfway leaves the key, which `ssl-csr` keeps using.
- **Accepted:** the guard holds one way only. `vhost-enable` doesn't check for the certificate, so `ssl-remove` and then `vhost-enable` leave an enabled vhost without one. `nginx-test` then fails, and the app reloads nothing until `ssl-write` or `vhost-disable`. The app calls `ssl-write` before `vhost-enable`.
- **Where:** `internal/cert/cert.go`

## D-35: Where a site's PHP-FPM pool lives

- **Kind:** decision
- **Decided:** 2027-01-02, PR #8. From the bash helper's `php-pool-write`.
- **What:** a site's pool is `/etc/php/<version>/fpm/pool.d/<user>.conf`. `/etc/php`, the version's folder, its `fpm` and `pool.d` must be trusted folders (D-13), and every file goes through `internal/trust`. PHP-FPM counts as installed for a version when those folders are and `/usr/sbin/php-fpm<version>` is there. Otherwise both PHP commands refuse. `php-pool-write` takes only a site user on the site list, with the checks of D-22. It holds the list's lock from that check until its change is done, and reads every list file, as a vhost command does (D-21, D-26). The site list then gets `POOL`. One pool per site: a site whose list names another version's pool is refused. The stock `[www]` pool and the other files in `pool.d` are never touched. Server-wide PHP settings are the setup's: OPcache's permission check, upload progress off and the stock pool locked.
- **Why:** PHP-FPM's root process reads the pool, so only root may change it or its folders. A site user's name has an `_`, so its pool is never the stock `www.conf`, and the bash helper's name prefix for pools doesn't return. The bash helper rewrote OPcache's settings for servers it didn't set up. With new servers only, that doesn't return.
- **Accepted:** a site can't move to another PHP version. A server has one, the setup's, and the app never switches it. Switching comes with the feature that needs it.
- **Where:** `internal/php/php.go`, `internal/pool/pool.go`, `internal/siteuser/siteuser.go`

## D-36: php-pool-write writes its own text, and puts it back when PHP-FPM refuses it

- **Kind:** decision
- **Decided:** 2027-01-02, PR #8. From the bash helper's `php-pool-write`.
- **What:** `php-pool-write <php-version> <user>` writes the pool whole (D-15), mode 644, from the one text in the code. The only values in it are the checked site user and PHP version (D-17), and nginx's user as D-22 reads it. The pool `[<user>]` runs as the site user and its group. It listens on `/run/php/php<version>-fpm-<user>.sock`, the socket the vhost names (D-27), with `listen.owner` nginx's user, `listen.mode = 0600` and no `listen.group`. Workers start on demand: at most 5, idle 10 seconds, 500 requests each, 60 seconds a request. The first line says eehelper wrote the file and it must not be edited. A pool file that is there must be a trusted file. Every check comes first. Then `/usr/sbin/php-fpm<version> -t` runs through the runner (D-19). When it fails, the previous pool goes back whole, or the new one goes when there was none. The test's output goes to stderr, exit 1. Then the site list gets `POOL`. Then `/usr/bin/systemctl reload php<version>-fpm`.
- **Why:** PHP-FPM's root process reads the pool. No text from the caller reaches it, only three values whose types hold no space, `=`, `;`, quote, bracket or line break. Only nginx's user can open the socket, so no other site user reaches this site's PHP. A pool PHP-FPM refuses never stays to stop its next reload.
- **Accepted:** `php-fpm -t` tests all of PHP-FPM's config, so a broken file someone else put in `pool.d` fails this call too. A pool put back gets mode 644.
- **Where:** `internal/pool/pool.go`, `internal/pool/text.go`

## D-37: Session upload progress is locked off in every pool

- **Kind:** decision
- **Decided:** 2027-01-02, PR #8. From the bash helper, D-43.
- **What:** every pool `php-pool-write` writes holds `php_admin_flag[session.upload_progress.enabled] = off`. Fixed, not a setting.
- **Why:** the setup turns it off for all of PHP, but it is a per-directory setting, so one line in a site's `.user.ini` would turn it back on for that site. A `php_admin_flag` can't be changed by `.user.ini` or `ini_set()`. Current frameworks don't use it: their upload progress comes from the browser.
- **Accepted:** a pool eehelper doesn't write, such as the stock `[www]` pool, has only the setup's server-wide setting.
- **Where:** `internal/pool/text.go`

## D-38: php-fpm-reload

- **Kind:** decision
- **Decided:** 2027-01-02, PR #8. From the bash helper's `php-fpm-reload`.
- **What:** `php-fpm-reload <php-version>` runs `/usr/bin/systemctl reload php<version>-fpm`. It refuses when that version isn't installed (D-35). It prints what systemctl printed, on stdout, also when it fails. A program that fails gives exit 1.
- **Why:** systemd runs PHP-FPM, so the reload goes through it, as nginx's does (D-20). The bash helper called `service`, a shell script around `systemctl`.
- **Where:** `internal/php/php.go`

## D-39: Where a site's workers live

- **Kind:** decision
- **Decided:** 2027-01-02, PR #9. From the bash helper's Supervisor commands.
- **What:** a worker is the Supervisor program `<user>-<name>`: the site user, then the worker name the app gives (D-17). Its program is `/etc/supervisor/conf.d/<user>-<name>.conf`. Its log is `/var/log/supervisor/sites/<user>/<user>-<name>.log`. `/etc/supervisor`, `conf.d` and `/var/log/supervisor` must be trusted folders (D-13). Without `conf.d`, Supervisor counts as not installed. `supervisor-write` makes `sites` root's, 755, and `sites/<user>` root's, group the site user, 750. A folder there already must be trusted, and `sites/<user>` gets its group and mode again. Everything goes through `internal/trust`. `supervisor-write` and `supervisor-remove` take only a site user on the site list, with the checks of D-22. They hold the list's lock from that check until their change is done, and read every list file (D-21). The site list gets no key for workers.
- **Why:** Supervisor's root process reads the program and opens the log. A site user's name has no `-` and a worker name no `_`, so each program name belongs to one site user, and no list has to say whose it is. The site reads its own logs, but can't write their folder, so it can't swap a log for a link. The bash helper's name prefix, with the domain in it, and its `supervisor-remove-site`, `supervisor-pause` and `supervisor-resume` were for take-overs, so they don't return.
- **Where:** `internal/supervisor/supervisor.go`, `internal/worker/worker.go`, `internal/siteuser/siteuser.go`

## D-40: supervisor-write writes its own text, with the command from stdin

- **Kind:** decision
- **Decided:** 2027-01-02, PR #9. From the bash helper's `supervisor-write`.
- **What:** `supervisor-write <user> <name> <directory> <processes>` reads the command on stdin before it takes the lock: at most 4 KiB, with at most one line feed after it. The command is one line of printable ASCII, not only spaces. It has no `%`, which Supervisor expands, and no `;` or `#` after a space, where Supervisor's config reader starts a comment. It is never logged (D-16), and a refusal never prints it. `<directory>` is a path (D-17) inside `/srv/sites/<user>/<domain>/`, with the domain the list has for that user. root never opens it. `<processes>` is 1 to 32. Every check comes first. Then the log folder (D-39), then the program, written whole (D-15), mode 644, from the one text in the code. A program file there already must be a regular file. The only values in it are the checked user, name, directory, processes and command. The program runs as the site user, in that directory: `numprocs` processes named `%(program_name)s_%(process_num)02d`, started and restarted by Supervisor, with 3600 seconds to stop, and stderr in the log. The first line says eehelper wrote the file and it must not be edited.
- **Why:** Supervisor's root process reads the program. The only text from the caller is the command, and it can't end its line, start a comment or reach Supervisor's expansion. So Supervisor reads exactly the command that was checked. A `%` it can't expand would stop it reading its config, with every site's workers. Supervisor splits the command itself, with no shell, and runs it as the site user. It changes into the directory after it switched to the site user, so a link there leads only where the site user can go anyway. Reading stdin before the lock keeps a slow caller from holding up other calls.
- **Accepted:** the worker gets Supervisor's environment, as with the bash helper. Before it switches user, Supervisor checks as root that the command's file is there and can run. A command that names a path in the site's folder can so tell the site, in its log, whether a root-only file exists.
- **Where:** `internal/worker/worker.go`, `internal/worker/text.go`

## D-41: A worker's stop reaches its whole process group

- **Kind:** decision
- **Decided:** 2027-01-02, PR #9. From the bash helper, D-51.
- **What:** every program `supervisor-write` writes has `stopasgroup=true` and `killasgroup=true`. Supervisor sends the stop signal, and the kill after `stopwaitsecs`, to the worker's process group, not only to the process it started. Fixed, not a setting. Supervisor starts each process as the leader of a group of its own, so the signal reaches only that worker and the children it started.
- **Why:** sent to the worker's own process alone, the stop never reaches a child it started. The child can outlive the worker: it keeps running after a restart, or is killed later without the grace time its parent had.
- **Accepted:** every process in the group gets the signal at once, so a worker can't stop its children itself, in its own order. A child that starts a group of its own isn't reached.
- **Where:** `internal/worker/text.go`

## D-42: supervisor-remove and supervisor-update

- **Kind:** decision
- **Decided:** 2027-01-02, PR #9. From the bash helper's commands of the same names.
- **What:** `supervisor-remove <user> <name>` takes away only `/etc/supervisor/conf.d/<user>-<name>.conf`, with the checks of D-39. One that is there must be a regular file. When it isn't there, nothing changes. Its log stays. `supervisor-update` is refused while the systemd unit `eehelper-supervisor-update` is active. Then it runs `/usr/bin/supervisorctl reread` through the runner (D-19), and prints what it printed, also when it fails. A failed `reread` stops it: exit 1. Then `/usr/bin/systemd-run --unit=eehelper-supervisor-update --collect --quiet --property=RuntimeMaxSec=65min /usr/bin/supervisorctl update`, through the runner, starts `update` as a transient service. systemd stops it after 65 minutes: a worker's `stopwaitsecs`, an hour, and five minutes more. The command prints one line saying the update started, and returns. `update` runs to its end in that unit, also after the caller is gone. Its output goes to the journal. `--collect` unloads the unit when it ends, failed too. The write and remove commands don't run it: the app calls it after them.
- **Why:** another site user's worker has another name, so `supervisor-remove` can't reach it. At `update`, Supervisor starts, stops and restarts only what changed, so one call after several changes is enough. `update` waits while a changed or removed worker stops, and a queue worker finishes its job first, for up to `stopwaitsecs`, an hour. The caller doesn't wait for that, and the limit lets one worker's whole stop finish. No program root starts runs without a limit (D-19), so an update that hangs doesn't keep every site's next one refused. An error in a program still comes back at once, from `reread`.
- **Accepted:** the caller doesn't see `update`'s output, or whether it failed: both are in the journal. A call while an update still runs is refused, and its change waits until the app calls again. A worker that stops slowly holds up every site's next update, for up to an hour per stop. A run cut off after 65 minutes leaves its change, such as a stopped worker, until the next `supervisor-update`. Several slow stops in one run can pass the limit, and the workers not yet done wait too. A worker still stopping after a cut-off makes the next `update` fail at it and skip the workers after it, until it has stopped. The caller sees none of this. The check lets through what it doesn't see as running, such as a unit still stopping or a second call started during `reread`. systemd then starts no second unit, and the call fails at `systemd-run`, exit 1.
- **Where:** `internal/worker/worker.go`, `internal/supervisor/supervisor.go`

## D-43: Where a site's scheduler lives

- **Kind:** decision
- **Decided:** 2027-01-02, PR #10. From the bash helper's `cron-write` and `cron-remove`.
- **What:** a site's scheduler has the cron file `/etc/cron.d/site-<user>`. Each later cron job gets a file of its own, `/etc/cron.d/site-<user>-<name>`, beside the scheduler's. A site user's name has no `-`, so the two never meet. `/etc/cron.d` must be a trusted folder (D-13). Without it, cron counts as not installed, and both commands refuse. Everything goes through `internal/trust`. `scheduler-write` and `scheduler-remove` take only a site user on the site list, with the checks of D-22. They hold the list's lock from that check until their change is done, and read every list file (D-21). The site list gets `SCHEDULER` once the file is written.
- **Why:** cron's root process reads the file and runs its line as the user it names, so only root may change it or its folder. cron skips a name in `cron.d` with a dot, and a site user's name has none. The `site-` prefix keeps the name clear of a package's own file, since some have an `_` too. The bash helper's `crontab-remove-lines` and `crontab-restore` were for take-overs, so they don't return.
- **Where:** `internal/cron/cron.go`, `internal/scheduler/scheduler.go`, `internal/siteuser/siteuser.go`

## D-44: scheduler-write builds its own line

- **Kind:** decision
- **Decided:** 2027-01-02, PR #10. From the bash helper's `cron-write`, stricter.
- **What:** `scheduler-write <user> <php-version>` reads no stdin. PHP's CLI for that version, `/usr/bin/php<version>`, must be a trusted file in a trusted folder (D-13), or it refuses. Every check comes first. Then the cron file, written whole (D-15), mode 644, from the one text in the code. A cron file there already must be a regular file. The only values in it are the checked user and PHP version (D-17), and the domain the list has for that user. Its line is `* * * * * <user> /usr/bin/php<version> /srv/sites/<user>/<domain>/current/artisan schedule:run > /dev/null 2>&1`. The first line says eehelper wrote the file and it must not be edited. The file ends with a line feed. A write's temp name starts with a dot, so cron never reads a half-written file. Then the site list gets `SCHEDULER`. cron reads `cron.d` again by itself, with no reload.
- **Why:** the bash helper took the line on stdin and matched it against this same fixed line. Built here, no text from the caller reaches cron. The values hold no space, `%`, line break or character the shell reads, so cron and the shell run exactly this line, as the site user. cron skips a last line without a line feed.
- **Accepted:** the version isn't checked against the site's pool. A server has one PHP version, the setup's.
- **Where:** `internal/scheduler/scheduler.go`, `internal/scheduler/text.go`, `internal/php/php.go`

## D-45: scheduler-remove

- **Kind:** decision
- **Decided:** 2027-01-02, PR #10. From the bash helper's `cron-remove`.
- **What:** `scheduler-remove <user>` takes away only `/etc/cron.d/site-<user>`, with the checks of D-43, and clears `SCHEDULER`. A file that is there must be a regular file. When neither the file nor `SCHEDULER` is there, nothing changes. One without the other is put right: both go.
- **Why:** another site user's file, or a later cron job's, has another name, so `scheduler-remove` can't reach it. A call that stopped between the file and the list is finished by the next one.
- **Where:** `internal/scheduler/scheduler.go`
