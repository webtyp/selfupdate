package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"webtyp.com/selfupdate"
)

// An app that is not on the internet is installed without a tunnel token, and cloudflared is not one of its services.
func TestInstall_WithoutTunnelTokenStartsNoTunnel(t *testing.T) {
	services := func(token string) (string, string) {
		root := t.TempDir()
		cfg := selfupdate.InstallConfig{
			Repo: appRepo, Root: root, GitHubToken: "gh", TunnelToken: token, DNSToken: "dns",
			Releases:           keylessRelease(t, "v1.0.0", "app-signed"),
			SupervisorReleases: supervisorRelease(supervisorRef, "signed"),
			VerifyRelease:      signedByApp,
			Engine:             func(string) selfupdate.Engine { return &fakeEngine{healthy: true} },
			Up:                 func(string, ...string) error { return nil },
			Chown:              func(string, int, int) error { return nil },
		}
		if _, err := selfupdate.Install(cfg); err != nil {
			t.Fatalf("Install(token %q): %v", token, err)
		}
		dir := filepath.Join(root, "acme-shop")
		if exec.Command("docker", "compose", "version").Run() != nil {
			t.Skip("docker compose is not installed")
		}
		cmd := exec.Command("docker", "compose", "config", "--services") // what `up -d` would start
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("docker compose config: %v\n%s", err, out)
		}
		return string(out), dir
	}
	without, dir := services("")
	if strings.Contains(without, selfupdate.ServiceTunnel) || !strings.Contains(without, selfupdate.ServiceApp) {
		t.Errorf("services without a token = %q, want the app and no tunnel", without)
	}
	if _, err := os.Stat(filepath.Join(dir, selfupdate.DirSecrets, selfupdate.SecretTunnelToken)); !os.IsNotExist(err) {
		t.Errorf("an empty tunnel secret was written: %v", err)
	}
	if with, _ := services("tun"); !strings.Contains(with, selfupdate.ServiceTunnel) {
		t.Errorf("services with a token = %q, want the tunnel too", with)
	}
}
