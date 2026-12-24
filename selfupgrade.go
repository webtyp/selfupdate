package selfupdate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"webtyp.com/update"
	"webtyp.com/update/keyless"
)

// D40: selfupdate keeps itself current the way every webtyp binary does (skill binary-release): before installing an
// app it installs its own latest signed release over itself and runs again with the same arguments. The path and the
// arguments do not change, so the D39 sudoers line keeps matching and nobody reinstalls it by hand.

// binaryName is the cmd/ the release workflow builds (update.AssetName(binaryName, target)).
const (
	binaryName = "selfupdate"
	githubURL  = "https://github.com/"
)

// ErrBinaryWritable: the selfupdate binary or its folder can be written by someone other than root, so a sudoers
// line naming it would hand root to that someone (S1). Nothing is installed or written.
var ErrBinaryWritable = errors.New("selfupdate: the binary or its folder is writable by a user other than root")

// SelfUpdateConfig configures UpdateSelf. Only Version is required.
type SelfUpdateConfig struct {
	Version string // the running version (main.Version, set by the release build); "dev" or "" never updates
	Exe     string // "" = the running executable, symlinks resolved

	Source      update.ReleaseSource    // zero = SupervisorRepo's releases, keyless-verified
	Relaunch    func(exe string) error  // nil = replace this process with exe and the same arguments
	CheckBinary func(path string) error // nil = RootOnlyWritable
	Log         io.Writer               // nil = io.Discard
}

// UpdateSelf installs the latest signed release of selfupdate over the running binary when it is strictly newer
// (never a lower version: S3) and relaunches; it returns nil without doing anything when this one is current. The
// binary and its folder must be writable only by root before it is replaced (S1).
// Example (cmd/selfupdate): if err := selfupdate.UpdateSelf(selfupdate.SelfUpdateConfig{Version: Version}); err != nil { … }
func UpdateSelf(cfg SelfUpdateConfig) error {
	logOut := cfg.Log
	if logOut == nil {
		logOut = io.Discard
	}
	src := cfg.Source
	if src.URL == "" {
		src = update.ReleaseSource{
			URL:      githubURL + SupervisorRepo,
			Download: update.DefaultDownload,
			Verify: func(sums, bundle []byte, tag string) error {
				return keyless.Verify(sums, bundle, update.ReleaseOf(SupervisorRepo), tag)
			},
		}
	}
	latest, err := update.ResolveLatestVersion(src.URL, src.Download)
	if err != nil {
		return fmt.Errorf("selfupdate: cannot check its own release: %w", err)
	}
	if !update.IsOutdated(cfg.Version, latest) {
		return nil
	}
	exe := cfg.Exe
	if exe == "" {
		if exe, err = os.Executable(); err != nil {
			return err
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
	}
	check := cfg.CheckBinary
	if check == nil {
		check = RootOnlyWritable
	}
	if err := check(exe); err != nil {
		return err
	}
	fmt.Fprintf(logOut, "selfupdate %s → %s (signed release of %s)\n", cfg.Version, latest, SupervisorRepo)
	asset := update.AssetName(binaryName, update.Target{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH})
	backup, err := update.InstallRelease(src, asset, latest, exe)
	if err != nil {
		return err
	}
	relaunch := cfg.Relaunch
	if relaunch == nil {
		relaunch = relaunchSelf
	}
	if err := relaunch(exe); err != nil {
		_ = update.Rollback(exe, backup)
		return fmt.Errorf("selfupdate: the new binary did not start, rolled back: %w", err)
	}
	_ = os.Remove(backup)
	return nil
}
