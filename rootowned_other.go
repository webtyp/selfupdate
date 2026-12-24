//go:build !unix

package selfupdate

import "errors"

// errUnixOnly: the server side of selfupdate (sudoers, re-exec) exists only on Linux servers.
var errUnixOnly = errors.New("selfupdate: installing on a server needs Linux")

// RootOnlyWritable is unix-only: on other systems it always refuses.
func RootOnlyWritable(string) error { return errUnixOnly }

func relaunchSelf(string) error { return errUnixOnly }
