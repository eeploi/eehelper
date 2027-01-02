# eehelper

The only command the app may run as root on your server.

The app connects to your server as a normal user. That user may run one program as root: this one. It has a fixed list of commands. Each command checks its arguments and does one fixed thing. Anything else is refused.

This is the start: a few commands, and no release yet. `eehelper --help` lists them.

## The promise

Every line that runs as root is public source, and the binary rebuilds to the signed SHA-256.

`eehelper version` prints the version, the commit and the Go version it was built from.

## Config

The setup writes `/etc/eehelper/eehelper.conf`, owned by root and not writable by group or others:

```
DEPLOY_USER=<name>
```

eehelper runs only through sudo, as that user. `version` and `--help` run for anyone.

Site users need the `acl` package, for `setfacl`.

vhosts need `/etc/nginx/sites-available` and `sites-enabled`, and an `nginx.conf` that includes `sites-enabled/*`. `/var/log/nginx` must be root's, not writable by group or others.

Certificates live in `/etc/nginx/ssl`, root's and not writable by group or others. `ssl-csr` makes it when it is missing. The private key never leaves the server.

PHP-FPM needs `/etc/php/<version>/fpm/pool.d`, root's and not writable by group or others, and `/usr/sbin/php-fpm<version>`. eehelper writes only each site's own pool. The setup owns the rest: OPcache's permission check on (`opcache.validate_permission`), session upload progress off, and the stock `[www]` pool locked.

Workers need Supervisor, with a config that includes `/etc/supervisor/conf.d/*.conf`. `/etc/supervisor`, `conf.d` and `/var/log/supervisor` must be root's, not writable by group or others. Each worker runs as its site user. `supervisor-update` hands `supervisorctl update` to systemd and returns at once. Its output is in the journal: `journalctl -u eehelper-supervisor-update`.

The scheduler needs cron, with `/etc/cron.d` root's and not writable by group or others, and PHP's CLI, `/usr/bin/php<version>`. `scheduler-write` writes each site's `artisan schedule:run` line, run every minute as its site user.

## Build

You need git and Go 1.21 or newer. Go fetches the version that `go.mod` pins.

```bash
bin/build amd64
bin/build arm64
```

The binaries land in `dist/`, and the script prints their SHA-256. The same commit gives the same SHA-256 on any machine.

## Tests

```bash
go test ./...
```

## More

- [Decisions](DECISIONS.md): the choices made on purpose. Read it before an audit.
- [Changelog](CHANGELOG.md)
