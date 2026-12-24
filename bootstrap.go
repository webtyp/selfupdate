package selfupdate

import "webtyp.com/update"

const installScriptHeader = "# GENERATED FILE — do not edit manually.\n# Produced by webtyp.com/selfupdate (InstallScriptSh) and kept in sync by a test.\n"

// InstallScriptSh returns scripts/install.sh: downloads the latest signed release of webtyp/selfupdate,
// verifies checksums.txt with pinned cosign, installs /usr/local/bin/selfupdate (root-owned 0755),
// and runs it with the caller's arguments (e.g. `host`).
func InstallScriptSh() string {
	return update.InstallScriptSh(update.BootstrapScript{
		Repo:        SupervisorRepo,
		Command:     binaryName,
		InstallPath: BinPath,
		Header:      installScriptHeader,
	})
}
