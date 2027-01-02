# Changelog

All notable changes to eehelper. A pull request adds its line under Unreleased. A release moves those lines under a heading `## <version>`. No dates: a release's date is its GitHub release and tag (D-10 in `DECISIONS.md`).

## Unreleased

- The first code: the layout, a build that gives the same SHA-256 every time, CI for amd64 and arm64, our own minisign check, and one command, `version`.
- The checks before every command: only the deploy user through sudo, a trusted config file, the system log, and the argument types the commands share.
- `nginx-test` and `nginx-reload`, and one way to run a program: fixed environment, time limit, capped output. Every resource limit gets a fixed value before a command runs.
- Site users: one Linux user per site, the site list root keeps, and three commands, `site-user-create`, `run-as` and `releases-own`.
- A review of all code so far: simpler code, and a test that allows only the two modules and starts programs only through one package. `nproc` and `sigpending` get the kernel's default, no longer unlimited.
- vhosts: `vhost-write` writes a site's nginx vhost from one fixed text, `vhost-enable` and `vhost-disable` switch it on and off, `vhost-remove` takes it away. Only for a domain on the site list.
- Certificates: `ssl-csr` makes a site's private key, once, and prints a certificate request. `ssl-write` writes the certificate that comes back. `ssl-remove` takes both away. Only for a domain on the site list.
- PHP-FPM: `php-pool-write` writes a site's own pool from one fixed text, tests PHP-FPM's config and reloads it. `php-fpm-reload` reloads PHP-FPM for one version. Only for a site user on the site list.
- Supervisor: `supervisor-write` writes a site's worker from one fixed text, with its command from stdin, run as the site user. `supervisor-remove` takes it away. `supervisor-update` makes Supervisor read the change, and applies it in the background. Only for a site user on the site list.
- Scheduler: `scheduler-write` writes a site's scheduler line to cron, built by eehelper itself, run every minute as the site user. `scheduler-remove` takes it away. Only for a site user on the site list.
