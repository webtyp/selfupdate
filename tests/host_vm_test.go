package tests

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"webtyp.com/selfupdate"
	"webtyp.com/vm"
)

// TestHostProvisioningInDebian13VM boots a clean Debian 13 KVM virtual machine,
// installs the locally built selfupdate binary, runs `selfupdate host` twice
// (proving idempotency), and verifies every D1/D5/D6/D9 host invariant.
//
// Run: WEBTYP_VM_TEST=1 go test -v -run TestHostProvisioningInDebian13VM ./...
func TestHostProvisioningInDebian13VM(t *testing.T) {
	if os.Getenv("WEBTYP_VM_TEST") != "1" {
		t.Skip("set WEBTYP_VM_TEST=1 to run the live Debian 13 KVM provisioning test")
	}

	imagePath := os.Getenv("WEBTYP_VM_DEBIAN13")
	if imagePath == "" {
		home, _ := os.UserHomeDir()
		imagePath = filepath.Join(home, "Dev", "VM", "ISOS", vm.Debian13.Filename)
	}
	if _, err := os.Stat(imagePath); err != nil {
		t.Skipf("Debian 13 base image not found at %s", imagePath)
	}

	// Build linux/amd64 selfupdate binary from the local tree.
	binPath := filepath.Join(t.TempDir(), "selfupdate")
	build := exec.Command("go", "build", "-o", binPath, "./cmd/selfupdate")
	build.Dir = filepath.Join("..")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build selfupdate: %v\n%s", err, out)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	machine, err := vm.Start(ctx, vm.Config{
		Name:      "debian13-host-test",
		BaseImage: imagePath,
		CPUs:      2,
		MemoryMB:  2048,
		DiskGB:    15,
		SSHUser:   "root",
		Log:       vmTestWriter{t},
	})
	if err != nil {
		t.Fatalf("vm.Start: %v", err)
	}
	defer machine.Close()

	// Install binary as root:root 0755 (same as scripts/install.sh).
	if err := machine.CopyFile(ctx, binPath, selfupdate.BinPath, 0o755); err != nil {
		t.Fatalf("CopyFile selfupdate: %v", err)
	}

	// Run 1: full host provisioning (skip full apt-get upgrade for test speed; installs all required packages).
	stdout, stderr, err := machine.Exec(ctx, "SKIP_APT_UPGRADE=1 "+selfupdate.BinPath+" host")
	if err != nil {
		t.Fatalf("selfupdate host (run 1): %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	t.Logf("run 1 stderr:\n%s", stderr)

	// After hardening, root SSH login MUST be rejected (PermitRootLogin no).
	if _, _, err := machine.Exec(ctx, "whoami"); err == nil {
		t.Fatal("security defect: root SSH login succeeded after selfupdate host hardening")
	}
	t.Log("root SSH login rejected as expected ✅")

	// Verify invariants over real SSH as admin and deploy:
	checkAs := func(user, desc, cmd, wantSubstr string) {
		t.Helper()
		out, errOut, err := machine.ExecAs(ctx, user, cmd)
		if err != nil {
			t.Fatalf("%s (%s@vm: %s): %v\nstdout: %s\nstderr: %s", desc, user, cmd, err, out, errOut)
		}
		if wantSubstr != "" && !strings.Contains(out, wantSubstr) {
			t.Fatalf("%s: got %q, want substring %q", desc, out, wantSubstr)
		}
	}

	checkAs(selfupdate.UserAdmin, "admin in sudo group", "id -nG", "sudo")
	checkAs(selfupdate.UserDeploy, "deploy exists", "id -nG", "deploy")
	outDeployGroups, _, err := machine.ExecAs(ctx, selfupdate.UserDeploy, "id -nG")
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range strings.Fields(outDeployGroups) {
		if g == "sudo" {
			t.Fatalf("D5 violated: deploy must NOT be in sudo group (groups: %q)", outDeployGroups)
		}
	}
	// deploy must NOT have generic sudo:
	if _, _, err := machine.ExecAs(ctx, selfupdate.UserDeploy, "sudo -n true"); err == nil {
		t.Fatal("D5 violated: deploy was allowed to run generic `sudo -n true`")
	}
	checkAs(selfupdate.UserDeploy, "unattended-upgrades enabled", "cat /etc/apt/apt.conf.d/20auto-upgrades", `Unattended-Upgrade "1"`)
	checkAs(selfupdate.UserDeploy, "sshd drop-in written", "cat /etc/ssh/sshd_config.d/10-webtyp.conf", "PermitRootLogin no")
	checkAs(selfupdate.UserDeploy, "nftables config written", "cat /etc/nftables.conf", "policy drop")
	checkAs(selfupdate.UserDeploy, "docker installed", "command -v docker", "docker")

	// Run 2: verify idempotency running as deploy via `sudo -n /usr/local/bin/selfupdate host` (D5 end-to-end!).
	_, stderr2, err := machine.ExecAs(ctx, selfupdate.UserDeploy, "sudo -n "+selfupdate.BinPath+" host")
	if err != nil {
		t.Fatalf("selfupdate host (run 2 as deploy via sudo -n): %v\nstderr: %s", err, stderr2)
	}
	t.Logf("run 2 (idempotent via deploy sudo -n) passed ✅")
}

type vmTestWriter struct{ t *testing.T }

func (w vmTestWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimSpace(string(p)))
	return len(p), nil
}
