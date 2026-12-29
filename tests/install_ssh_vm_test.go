package tests

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"webtyp.com/deploy"
	"webtyp.com/selfupdate"
)

// TestTargetInstallsOverRealSSH: DEPLOY on this machine against a real server, with a user who has no administrator
// password. acme/shop does not exist, so the last answer is GitHub refusing the token: by then the keys arrived.
//
// Run: WEBTYP_VM_TEST=1 go test -v -run TestTargetInstallsOverRealSSH ./...
func TestTargetInstallsOverRealSSH(t *testing.T) {
	ctx, machine := debianWithSelfupdate(t)
	must := func(why, cmd string) string {
		t.Helper()
		out, errOut, err := machine.Exec(ctx, cmd)
		if err != nil {
			t.Fatalf("%s: %v\n%s\n%s", why, err, out, errOut)
		}
		return out
	}
	must("a user without administrator password", `set -e
useradd -m -s /bin/bash deploy; install -d -m 700 -o deploy /home/deploy/.ssh
install -m 600 -o deploy /root/.ssh/authorized_keys /home/deploy/.ssh/authorized_keys`)

	// Target runs the `ssh` of the PATH; this one adds what ~/.ssh/config would say about the machine.
	bin := t.TempDir()
	wrapper := fmt.Sprintf("#!/bin/sh\nexec /usr/bin/ssh -i %s -p %d -o LogLevel=ERROR -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null \"$@\"\n",
		machine.PrivateKeyPath(), machine.SSHPort())
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	maker := &fakeDNSMaker{}
	var logged strings.Builder
	tgt, err := selfupdate.NewTarget(selfupdate.TargetConfig{
		RootDir: appWithServerMain(t), Repo: "acme/shop", ServerSSH: "deploy@127.0.0.1",
		GitHubToken:      func() (string, error) { return "gh-secret", nil },
		CheckGitHubToken: func(string, string) error { return nil },
		DNSTokenMaker:    maker,
		Log:              func(a ...any) { fmt.Fprintln(&logged, a...) },
	})
	if err != nil {
		t.Fatal(err)
	}

	missing, err := tgt.Check(shopPlan, nil)
	if err != nil || len(missing) != 1 || missing[0].Fix != deploy.FixManual || !strings.Contains(string(missing[0].Steps[0]), "ssh -t deploy@127.0.0.1 sudo") {
		t.Fatalf("before the administrator's step: %+v, %v", missing, err)
	}
	if err := tgt.InstallVersion(shopPlan, "v1.0.0"); !errors.Is(err, selfupdate.ErrNoInstallRule) {
		t.Fatalf("install before the administrator's step: %v, want ErrNoInstallRule", err)
	}

	// The administrator's step, with Enter at each question: it leaves the rule even though it cannot install.
	_, _, _ = machine.Exec(ctx, "SUDO_USER=deploy "+selfupdate.BinPath+" install acme/shop </dev/null")
	if missing, err = tgt.Check(shopPlan, nil); err != nil || len(missing) != 0 {
		t.Fatalf("after the administrator's step: %+v, %v", missing, err)
	}

	err = tgt.InstallVersion(shopPlan, "v1.0.0")
	if !errors.Is(err, selfupdate.ErrNotInstalled) || !strings.Contains(err.Error(), "GitHub answered 401") {
		t.Fatalf("install: %v, want GitHub's refusal\n%s", err, logged.String())
	}
	if maker.made != 1 {
		t.Fatalf("DNS tokens made = %d", maker.made)
	}
	if seen := logged.String() + must("server logs", "journalctl --no-pager"); strings.Contains(seen, "gh-secret") || strings.Contains(seen, "dns-secret") {
		t.Fatal("a key is in a log")
	}
	if out, _, err := machine.ExecAs(ctx, "deploy", "sudo -n "+selfupdate.BinPath+" host"); err == nil {
		t.Fatalf("the rule allows more than the install: %s", out)
	}
	t.Log(logged.String())
}
