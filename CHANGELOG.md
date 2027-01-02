# Changelog

All notable changes to eehelper. A pull request adds its line under Unreleased. A release moves those lines under a heading `## <version>`. No dates: a release's date is its GitHub release and tag (D-10 in `DECISIONS.md`).

## Unreleased

- The first code: the layout, a build that gives the same SHA-256 every time, CI for amd64 and arm64, our own minisign check, and one command, `version`.
- The checks before every command: only the deploy user through sudo, a trusted config file, the system log, and the argument types the commands share.
- `nginx-test` and `nginx-reload`, and one way to run a program: fixed environment, time limit, capped output. Every resource limit gets a fixed value before a command runs.
- Site users: one Linux user per site, the site list root keeps, and three commands, `site-user-create`, `run-as` and `releases-own`.
- A review of all code so far: simpler code, and a test that allows only the two modules and starts programs only through one package. `nproc` and `sigpending` get the kernel's default, no longer unlimited.
