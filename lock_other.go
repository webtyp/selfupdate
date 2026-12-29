//go:build !unix

package selfupdate

// lockFile does nothing: the server side of selfupdate runs on Linux.
func lockFile(string) (func(), error) { return func() {}, nil }
