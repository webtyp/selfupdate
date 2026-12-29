//go:build unix

package selfupdate

import (
	"os"
	"syscall"
)

// lockFile waits until no other process holds path and holds it until the returned function runs. `selfupdate
// install` on the host and the supervisor in its container see the same file, so they never switch the app at once.
func lockFile(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, stateFileMode)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil // closing releases the lock
}
