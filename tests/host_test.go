package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"webtyp.com/selfupdate"
)

func TestHostRuleAndNFTables(t *testing.T) {
	rule := selfupdate.HostRule(selfupdate.UserDeploy)
	want := "deploy ALL=(root) NOPASSWD: /usr/local/bin/selfupdate host\n"
	if rule != want {
		t.Fatalf("HostRule = %q, want %q", rule, want)
	}

	withoutTS := selfupdate.RenderNFTables(false, false)
	if !strings.Contains(withoutTS, "tcp dport 22 accept") {
		t.Error("expected port 22 open when Tailscale is not active")
	}
	if strings.Contains(withoutTS, "tcp dport 443 accept") {
		t.Error("did not expect port 443 open when allowLANHTTPS is false")
	}

	withTSAndLAN := selfupdate.RenderNFTables(true, true)
	if strings.Contains(withTSAndLAN, "tcp dport 22 accept") {
		t.Error("expected port 22 closed when Tailscale is active")
	}
	if !strings.Contains(withTSAndLAN, "tcp dport 443 accept") {
		t.Error("expected port 443 open when allowLANHTTPS is true")
	}
	if !strings.Contains(withTSAndLAN, `iifname "tailscale0" accept`) {
		t.Error("expected tailscale0 rule")
	}
}

func TestHostComposeFile(t *testing.T) {
	y := selfupdate.HostComposeFile()
	for _, want := range []string{
		"name: webtyp-host",
		selfupdate.TunnelImage,
		selfupdate.EdgeNetwork,
		"external: true",
		"tunnel_token",
	} {
		if !strings.Contains(y, want) {
			t.Errorf("HostComposeFile missing %q", want)
		}
	}
}

func TestHostBootstrapScriptInSync(t *testing.T) {
	want := selfupdate.InstallScriptSh()
	scriptPath := filepath.Join("..", "scripts", "install.sh")
	got, _ := os.ReadFile(scriptPath)
	if string(got) != want {
		if err := os.MkdirAll(filepath.Dir(scriptPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(scriptPath, []byte(want), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Fatalf("%s was out of sync and has just been regenerated.", scriptPath)
	}
	if _, err := exec.LookPath("bash"); err == nil {
		if out, err := exec.Command("bash", "-n", scriptPath).CombinedOutput(); err != nil {
			t.Fatalf("scripts/install.sh failed bash -n: %v\n%s", err, out)
		}
	}
}
