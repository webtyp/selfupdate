package selfupdate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	dirDockerDropIn  = "/etc/systemd/system/docker.service.d"
	fileDockerDropIn = "10-webtyp-bridges.conf"
	dockerDropInMode = 0o644
	dockerDropInDir  = 0o755

	// keepBridgesOpen leaves one ACCEPT for traffic that only crosses a network bridge of this machine.
	keepBridgesOpen = `for t in /usr/sbin/iptables /usr/sbin/ip6tables; do ` +
		`$t -w -C FORWARD -m physdev --physdev-is-bridged -j ACCEPT 2>/dev/null || ` +
		`$t -w -I FORWARD -m physdev --physdev-is-bridged -j ACCEPT || exit 1; done`

	dockerDropIn = "# Written by webtyp.com/selfupdate (docker.go). DO NOT EDIT.\n" +
		"# Why: Docker sets the FORWARD policy to DROP, which also cuts virtual machines on a network bridge.\n" +
		"# This runs before every Docker start, so they never lose the network. If it fails, Docker does not start.\n" +
		"[Service]\n" +
		"ExecStartPre=/bin/sh -c '" + keepBridgesOpen + "'\n"
)

// dockerPackages are Debian's own packages, installed without the recommended ones: those bring needrestart, which
// restarts other services of the machine.
var dockerPackages = []string{"docker.io", "docker-cli", "docker-compose", "iptables", "ca-certificates"}

var (
	// ErrNoApt: Docker is missing and this system has no apt-get to install it with.
	ErrNoApt = errors.New("selfupdate: Docker is missing and only Debian (apt-get) can install it automatically; install Docker with its compose plugin and repeat")
	// ErrDockerNotReady: Docker was installed but does not answer. It was stopped and disabled.
	ErrDockerNotReady = errors.New("selfupdate: Docker does not answer after installing it")
)

// InstallDocker leaves Docker and `docker compose` working on this machine, without cutting the network of the
// virtual machines it already runs. A Docker that already works is kept: no package is touched and it is not
// restarted. It never changes the firewall, sshd or the users, so it is safe on a server that does other jobs.
// Example: if err := selfupdate.InstallDocker(os.Stderr); err != nil { … }
func InstallDocker(log io.Writer) error {
	if os.Geteuid() != 0 {
		return ErrNotRoot
	}
	if log == nil {
		log = io.Discard
	}
	installed := dockerAnswers() == nil

	// The rule goes first: installing the package starts Docker at once.
	if err := os.MkdirAll(dirDockerDropIn, dockerDropInDir); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dirDockerDropIn, fileDockerDropIn), []byte(dockerDropIn), dockerDropInMode); err != nil {
		return err
	}
	if err := runCmdEnv(nil, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	if installed {
		return runCmdEnv(nil, "/bin/sh", "-c", keepBridgesOpen)
	}

	if _, err := exec.LookPath("apt-get"); err != nil {
		return ErrNoApt
	}
	fmt.Fprintln(log, "→ installing Docker")
	if err := runCmdEnv(nil, "apt-get", "update", "-qq"); err != nil {
		return err
	}
	args := append([]string{"install", "-y", "-qq", "--no-install-recommends"}, dockerPackages...)
	if err := runCmdEnv([]string{"DEBIAN_FRONTEND=noninteractive"}, "apt-get", args...); err != nil {
		return err
	}
	err := runCmdEnv(nil, "systemctl", "enable", "--now", "--quiet", "docker")
	if err == nil {
		err = dockerAnswers()
	}
	if err != nil {
		_ = runCmdEnv(nil, "systemctl", "disable", "--now", "docker.socket", "docker.service")
		return fmt.Errorf("%w: %v", ErrDockerNotReady, err)
	}
	fmt.Fprintln(log, "→ Docker ready")
	return nil
}

// dockerAnswers is nil when both the Docker service and its compose plugin work.
func dockerAnswers() error {
	for _, args := range [][]string{{"info"}, {"compose", "version"}} {
		if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("docker %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}
