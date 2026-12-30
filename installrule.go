package selfupdate

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// D39: what needs root on the server is a named operation, never a generic sudo. The first `sudo selfupdate install
// <owner/repo>` leaves one sudoers line that lets the person who ran it repeat that exact command line without a
// password, so DEPLOY and the MCP can run it over SSH (`sudo -n`); no other subcommand, repo or program is allowed.
const (
	// BinPath is where the installer places the selfupdate binary; the sudoers line names it, so callers run it by
	// this absolute path.
	BinPath = "/usr/local/bin/selfupdate"
	// DirSudoers holds the drop-in files sudo reads.
	DirSudoers = "/etc/sudoers.d"
	// CommandInstall is the subcommand that installs or updates an app: `selfupdate install <owner/repo>`.
	CommandInstall = "install"
	// CommandAllowInstall is the subcommand DEPLOY runs once as administrator: `selfupdate allow-install <user>
	// <owner/repo> [publisher]`.
	CommandAllowInstall = "allow-install"

	installRulePrefix = "selfupdate-"
	installRuleMode   = 0o440
	rootUser          = "root"
)

var (
	// ErrSudoUser: the user of the sudoers line is not a plain Unix user name, so none is written.
	ErrSudoUser = errors.New("selfupdate: not a plain user name other than root")
	// ErrInstallRuleInvalid: visudo rejected the line; nothing was installed.
	ErrInstallRuleInvalid = errors.New("selfupdate: visudo rejected the install rule")
)

// InstallCommand is the exact command line the sudoers rule allows and DEPLOY runs, e.g.
// "/usr/local/bin/selfupdate install acme/shop".
func InstallCommand(repo string) string { return BinPath + " " + CommandInstall + " " + repo }

// RootCommands are the exact command lines this version of selfupdate needs to run as root for repo (D40). The list
// lives here, in signed code: a new one reaches every server with the next self-update, when install rewrites the rule.
func RootCommands(repo string) []string {
	return []string{InstallCommand(repo), ReceiveCommand(repo)}
}

// InstallRule is the sudoers file install leaves: one line per RootCommands entry, each letting user run exactly that
// command line without a password.
// Example: selfupdate.InstallRule("deploy", "acme/shop") starts with "deploy ALL=(root) NOPASSWD: /usr/local/bin/selfupdate install acme/shop\n"
func InstallRule(user, repo string) string {
	rule := ""
	for _, c := range RootCommands(repo) {
		rule += user + " ALL=(" + rootUser + ") NOPASSWD: " + c + "\n"
	}
	return rule
}

// AllowInstall lets user install repo and nothing else (D47): it creates the user without password or administrator
// groups when it does not exist, gives it the SSH keys that already enter as sudoUser (who ran sudo; "" = none) and
// writes InstallRule. It touches no firewall, SSH server, Docker or other user. It must run as root; repeating it is safe.
// publisher (EncodePublisher; "" = none) is the public key of a computer that may also send its own versions (Receive).
// Example: path, err := selfupdate.AllowInstall("deploy", "acme/shop", os.Getenv("SUDO_USER"), "")
func AllowInstall(user, repo, sudoUser, publisher string) (string, error) {
	if os.Geteuid() != 0 {
		return "", ErrNotRoot
	}
	if !validUser(user) {
		return "", ErrSudoUser
	}
	if !validRepo(repo) {
		return "", ErrAppRepo
	}
	// A user of the server that is not the automation one keeps its groups: it may be the administrator's own.
	if !userExists(user) || user == UserDeploy {
		if err := ensureUser(user, false); err != nil {
			return "", err
		}
	}
	if validUser(sudoUser) && sudoUser != user {
		if err := copySSHKeys(sudoUser, user); err != nil {
			return "", err
		}
	}
	if publisher != "" {
		if err := allowPublisher(DirPublishers, repo, publisher); err != nil {
			return "", err
		}
	}
	return writeInstallRule(DirSudoers, user, repo, visudoCheck, RootOnlyWritable)
}

// installRuleFile names the sudoers file of repo. sudo skips a file whose name has a dot, so it carries none.
func installRuleFile(repo string) string {
	return installRulePrefix + strings.NewReplacer(repoSlash, "-", domainDot, "_").Replace(repo)
}

// writeInstallRule writes InstallRule into dir/selfupdate-<owner>-<repo> (0440) after check accepts it as a whole file; it is
// written beside its final place under a name sudo skips (it contains a dot) and renamed only once valid.
func writeInstallRule(dir, user, repo string, check, checkBinary func(path string) error) (string, error) {
	if !validUser(user) {
		return "", ErrSudoUser
	}
	if err := checkBinary(BinPath); err != nil {
		return "", err
	}
	if !validRepo(repo) {
		return "", ErrAppRepo
	}
	final := filepath.Join(dir, installRuleFile(repo))
	tmp := final + ".new"
	if err := os.WriteFile(tmp, []byte(InstallRule(user, repo)), installRuleMode); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, installRuleMode); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := check(tmp); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("%w: %v", ErrInstallRuleInvalid, err)
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return final, nil
}

// visudoCheck validates one sudoers file with `visudo -cf`.
func visudoCheck(path string) error {
	out, err := exec.Command("visudo", "-cf", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

// validUser accepts the portable Unix user name set: a lowercase letter or underscore, then letters, digits, _ or -.
func validUser(s string) bool {
	if s == "" || s == rootUser || len(s) > 32 {
		return false
	}
	for i, r := range s {
		ok := r == '_' || (r >= 'a' && r <= 'z') || (i > 0 && (r == '-' || (r >= '0' && r <= '9')))
		if !ok {
			return false
		}
	}
	return true
}
