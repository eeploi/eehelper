package scheduler

import "strings"

// text is the one cron file, with @USER@, @PHP@ and @DOMAIN@ where the
// checked values go.
//
// D-44: every minute, as the site user, PHP's CLI runs the site's artisan
// schedule:run. cron skips a last line without a line feed, so the file
// ends with one.
const text = `# Written by eehelper (scheduler-write). Do not edit: eehelper writes this file whole.
* * * * * @USER@ /usr/bin/php@PHP@ /srv/sites/@USER@/@DOMAIN@/current/artisan schedule:run > /dev/null 2>&1
`

// Text is the cron file of the site user user, for PHP version v and the
// domain the site list has for it. The caller checked user, v and domain
// against their types (D-17): none holds a space, %, line break or any
// character the shell reads.
func Text(user, v, domain string) []byte {
	return []byte(strings.NewReplacer("@USER@", user, "@PHP@", v, "@DOMAIN@", domain).Replace(text))
}
