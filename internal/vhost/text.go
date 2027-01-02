package vhost

import "strings"

// text is the one vhost, with @DOMAIN@, @USER@ and @PHP@ where the checked
// values go.
//
// D-27: HTTP answers with a redirect to HTTPS, to the domain itself, never
// to the Host the client sent. HTTPS serves the site's
// current release, with its certificate in /etc/nginx/ssl and its logs in
// /var/log/nginx, and hands PHP to the site's own PHP-FPM socket.
//
// D-28: only index.php runs. Its block comes first, as nginx takes the first
// regex location that matches; any other .php address answers 404.
const text = `# Written by eehelper (vhost-write). Do not edit: eehelper writes this file whole.
server {
    listen 80;
    listen [::]:80;
    server_name @DOMAIN@;
    return 301 https://@DOMAIN@$request_uri;
}

server {
    listen 443 ssl;
    listen [::]:443 ssl;
    http2 on;
    server_name @DOMAIN@;
    root /srv/sites/@USER@/@DOMAIN@/current/public;
    # nginx follows a link in the site only when the link and its target have the same owner.
    disable_symlinks if_not_owner from=/srv/sites/@USER@;

    ssl_certificate /etc/nginx/ssl/@DOMAIN@.crt;
    ssl_certificate_key /etc/nginx/ssl/@DOMAIN@.key;

    index index.php;
    charset utf-8;

    access_log /var/log/nginx/@DOMAIN@-access.log;
    error_log /var/log/nginx/@DOMAIN@-error.log;

    location / {
        try_files $uri $uri/ /index.php?$query_string;
    }

    location ~ ^/index\.php(/|$) {
        fastcgi_pass unix:/run/php/php@PHP@-fpm-@USER@.sock;
        fastcgi_param SCRIPT_FILENAME $realpath_root$fastcgi_script_name;
        include fastcgi_params;
        fastcgi_hide_header X-Powered-By;
    }

    location ~ \.php$ {
        return 404;
    }

    location ~ /\.(?!well-known).* {
        deny all;
    }
}
`

// Text is the vhost of domain, for the site user user and the PHP version
// php. The caller checked all three against their types (D-17): none holds a
// character nginx reads as more than a name.
func Text(domain, user, php string) []byte {
	return []byte(strings.NewReplacer("@DOMAIN@", domain, "@USER@", user, "@PHP@", php).Replace(text))
}
