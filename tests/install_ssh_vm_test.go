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

const adminPassword = "typed 0nce $x"

// TestTargetInstallsOverRealSSH: DEPLOY on this machine against a real server, from the administrator's password to
// the install. acme/shop does not exist, so the last answer is GitHub refusing the token: by then the keys arrived.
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
	// The administrator types a password for sudo. Preparing the server installs the published selfupdate: this
	// machine keeps the one of this tree, so the test covers it before it is published.
	must("an administrator", `set -e
useradd -m -s /bin/bash -G sudo boss; echo 'boss:`+adminPassword+`' | chpasswd
install -d -m 700 -o boss /home/boss/.ssh; install -m 600 -o boss /root/.ssh/authorized_keys /home/boss/.ssh/authorized_keys
mv /root/.ssh/authorized_keys /root/.ssh/only-for-this-test
printf 'Match User root\nAuthorizedKeysFile .ssh/only-for-this-test\n' > /etc/ssh/sshd_config.d/test.conf; systemctl reload ssh
printf '#!/bin/sh\nexit 0\n' > /usr/local/sbin/install; chmod 755 /usr/local/sbin/install`)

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
		RootDir: appWithServerMain(t), Repo: "acme/shop", ServerSSH: "deploy@127.0.0.1", ServerAdmin: "boss",
		GitHubToken:      func() (string, error) { return "gh-secret", nil },
		CheckGitHubToken: func(string, string) error { return nil },
		DNSTokenMaker:    maker,
		Log:              func(a ...any) { fmt.Fprintln(&logged, a...) },
	})
	if err != nil {
		t.Fatal(err)
	}

	// deploy does not exist on the server: the one thing to type is the administrator's password.
	missing, err := tgt.Check(shopPlan, nil)
	if err != nil || len(missing) != 1 || missing[0].Fix != deploy.FixInput || !missing[0].Secret {
		t.Fatalf("a new server: %+v, %v", missing, err)
	}
	if err := missing[0].Accept("not-it"); !errors.Is(err, selfupdate.ErrAdminPassword) {
		t.Fatalf("a wrong password: %v\n%s", err, logged.String())
	}
	for range 2 { // repeating it is safe
		if err := missing[0].Accept(adminPassword); err != nil {
			t.Fatalf("prepare the server: %v\n%s", err, logged.String())
		}
	}
	// The key of this computer is in the server from here on (the target below sends its own versions).
	laptop := newPublisher(t)
	key, err := selfupdate.EncodePublisher(laptop.public)
	if err != nil {
		t.Fatal(err)
	}
	direct, err := selfupdate.NewTarget(selfupdate.TargetConfig{
		RootDir: appWithServerMain(t), Repo: "acme/shop", ServerSSH: "deploy@127.0.0.1", ServerAdmin: "boss",
		Log: func(a ...any) { fmt.Fprintln(&logged, a...) },
		Direct: &selfupdate.Direct{Publisher: key, Package: func(version string) ([]byte, error) {
			return selfupdate.SentVersion{Version: version, Repo: "acme/shop", Compose: []byte("services: {}\n"), Image: savedImage(t, "ghcr.io/acme/shop:"+version, "")}.Pack(laptop.private)
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	must("the app's folder", "mkdir -p /opt/shop")
	if direct.Ready(shopPlan) {
		t.Fatal("a computer whose key is not in the server may send nothing")
	}
	if missing, err := direct.Check(shopPlan, nil); err != nil || len(missing) != 1 || !missing[0].Secret {
		t.Fatalf("a computer the server does not know: %+v, %v", missing, err)
	} else if err := missing[0].Accept(adminPassword); err != nil {
		t.Fatalf("add its key: %v\n%s", err, logged.String())
	}
	if !direct.Ready(shopPlan) {
		t.Fatalf("the key was added\n%s", logged.String())
	}
	if err := direct.InstallVersion(shopPlan, "v1.0.0"); err == nil || !strings.Contains(err.Error(), selfupdate.ErrNotInstalledYet.Error()) {
		t.Fatalf("the server read the signed version and has no app to update: %v\n%s", err, logged.String())
	}
	if out, _, err := machine.ExecAs(ctx, "deploy", "echo x >> "+selfupdate.DirPublishers+"/selfupdate-acme-shop"); err == nil {
		t.Fatalf("the user that sends versions can add its own keys: %s", out)
	}
	must("remove the app's folder", "rm -rf /opt/shop")

	if groups := must("groups of deploy", "id -nG deploy"); strings.TrimSpace(groups) != "deploy" && strings.TrimSpace(groups) != "deploy users" {
		t.Fatalf("deploy is in more groups than its own: %s", groups)
	}
	if missing, err = tgt.Check(shopPlan, nil); err != nil || len(missing) != 0 {
		t.Fatalf("after preparing it: %+v, %v", missing, err)
	}

	err = tgt.InstallVersion(shopPlan, "v1.0.0")
	if !errors.Is(err, selfupdate.ErrNotInstalled) || !strings.Contains(err.Error(), "GitHub answered 401") {
		t.Fatalf("install: %v, want GitHub's refusal\n%s", err, logged.String())
	}
	if maker.made != 1 {
		t.Fatalf("DNS tokens made = %d", maker.made)
	}
	if seen := logged.String() + must("server logs", "journalctl --no-pager"); strings.Contains(seen, adminPassword) || strings.Contains(seen, "gh-secret") || strings.Contains(seen, "dns-secret") {
		t.Fatal("a key is in a log")
	}
	if out, _, err := machine.ExecAs(ctx, "deploy", "sudo -n "+selfupdate.BinPath+" host"); err == nil {
		t.Fatalf("the rule allows more than the install: %s", out)
	}
	t.Log(logged.String())
}
