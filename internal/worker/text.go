package worker

import "strings"

// text is the one program, with @PROGRAM@, @COMMAND@, @DIRECTORY@, @USER@,
// @PROCESSES@ and @LOG@ where the checked values go.
//
// D-40: the program runs as the site user, in the site's folder, from the
// command the app gave. Its output goes to the site's own log folder.
//
// D-41: a stop, and the kill after stopwaitsecs, reach the worker's whole
// process group.
const text = `; Written by eehelper (supervisor-write). Do not edit: eehelper writes this file whole.
[program:@PROGRAM@]
process_name=%(program_name)s_%(process_num)02d
command=@COMMAND@
directory=@DIRECTORY@
user=@USER@
numprocs=@PROCESSES@
autostart=true
autorestart=true
stopasgroup=true
killasgroup=true
stopwaitsecs=3600
redirect_stderr=true
stdout_logfile=@LOG@
`

// Text is the program of the worker name of the site user user. The caller
// checked user, name, directory and processes against their types (D-17),
// and command as checkCommand does. None holds a line break or a %.
func Text(user, name, directory, processes, command string) []byte {
	return []byte(strings.NewReplacer(
		"@PROGRAM@", Program(user, name),
		"@COMMAND@", command,
		"@DIRECTORY@", directory,
		"@USER@", user,
		"@PROCESSES@", processes,
		"@LOG@", Log(user, name),
	).Replace(text))
}
