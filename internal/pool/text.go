package pool

import "strings"

// text is the one pool, with @USER@, @PHP@ and @NGINX@ where the checked
// values go.
//
// D-36: the pool runs as the site user, and listens on the socket the vhost
// names. Only nginx's user may open it: mode 0600 and no listen.group.
// Workers start on demand: 5 at most, idle 10 seconds, 500 requests each, 60
// seconds a request.
//
// D-37: session upload progress is locked off. A site's .user.ini or
// ini_set() can't change a php_admin_flag.
const text = `; Written by eehelper (php-pool-write). Do not edit: eehelper writes this file whole.
[@USER@]
user = @USER@
group = @USER@
listen = /run/php/php@PHP@-fpm-@USER@.sock
listen.owner = @NGINX@
listen.mode = 0600
pm = ondemand
pm.max_children = 5
pm.process_idle_timeout = 10s
pm.max_requests = 500
request_terminate_timeout = 60
php_admin_flag[session.upload_progress.enabled] = off
`

// Text is the pool of the site user user, for PHP version v, with nginx's
// user nginxUser on the socket. The caller checked user and v against their
// types (D-17), and nginxUser is as D-22 reads it: none holds a space, =, ;,
// quote, bracket or line break.
func Text(v, user, nginxUser string) []byte {
	return []byte(strings.NewReplacer("@USER@", user, "@PHP@", v, "@NGINX@", nginxUser).Replace(text))
}
