//go:build unix

package selfupdate

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// groupOrOtherWrite are the mode bits that let someone other than the owner change a file or a folder's entries.
const groupOrOtherWrite = 0o022

// RootOnlyWritable reports ErrBinaryWritable unless path and its folder belong to root and nobody else can write
// them: a sudoers line naming a binary someone else can replace is root for that someone (S1).
func RootOnlyWritable(path string) error {
	for _, p := range []string{path, filepath.Dir(path)} {
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != 0 || info.Mode().Perm()&groupOrOtherWrite != 0 {
			return fmt.Errorf("%w: %s (%v)", ErrBinaryWritable, p, info.Mode().Perm())
		}
	}
	return nil
}

// relaunchSelf replaces this process with exe and the same arguments and environment.
func relaunchSelf(exe string) error {
	return syscall.Exec(exe, os.Args, os.Environ())
}
