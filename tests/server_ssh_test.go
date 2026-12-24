package tests

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"webtyp.com/deploy"
	"webtyp.com/selfupdate"
)

func appWithServerMain(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "web", "server")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main(){}"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

var shopPlan = deploy.Plan{Name: "shop", Domain: "app.example.com", Target: selfupdate.Server}

func down(string) (int, error) { return http.StatusBadGateway, nil }

// Without SERVER_SSH, DEPLOY asks for it once (not a secret), saves it, and the install becomes automatic.
func TestTarget_AsksForTheServerSSHAndSavesIt(t *testing.T) {
	var saved string
	var ran []string
	tgt, err := selfupdate.NewTarget(selfupdate.TargetConfig{
		RootDir:       appWithServerMain(t),
		Probe:         down,
		Repo:          "acme/shop",
		SaveServerSSH: func(v string) error { saved = v; return nil },
		RunSSH: func(host string, args []string, line func(string)) error {
			ran = append([]string{host}, args...)
			line("app healthy (3s)")
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	missing, err := tgt.Check(shopPlan, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 2 || missing[0].Fix != deploy.FixInput || missing[0].Secret || missing[1].Fix != deploy.FixAutomatic {
		t.Fatalf("want [SSH address (input, not secret), install (automatic)], got %+v", missing)
	}
	if err := missing[0].Accept("-oProxyCommand=evil"); !errors.Is(err, selfupdate.ErrServerSSHValue) {
		t.Fatalf("an ssh option as destination: err = %v, want ErrServerSSHValue", err)
	}
	if err := missing[0].Accept(" deploy@203.0.113.7 "); err != nil || saved != "deploy@203.0.113.7" {
		t.Fatalf("Accept: err = %v, saved = %q", err, saved)
	}
	if err := tgt.Provision(shopPlan, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"deploy@203.0.113.7", "sudo", "-n", selfupdate.BinPath, selfupdate.CommandInstall, "acme/shop"}
	if strings.Join(ran, " ") != strings.Join(want, " ") {
		t.Fatalf("ssh ran %q, want exactly the typed install %q", ran, want)
	}
}

// Every line the server prints reaches the log, and a missing sudoers line names the one command to run once.
func TestTarget_ProvisionStreamsAndNamesTheFirstTimeCommand(t *testing.T) {
	var logged []string
	tgt, _ := selfupdate.NewTarget(selfupdate.TargetConfig{
		RootDir:   appWithServerMain(t),
		Probe:     down,
		Repo:      "acme/shop",
		ServerSSH: "deploy@203.0.113.7",
		Log:       func(a ...any) { logged = append(logged, a[0].(string)) },
		RunSSH: func(_ string, _ []string, line func(string)) error {
			line("sudo: a password is required")
			return errors.New("exit status 1")
		},
	})
	err := tgt.Provision(shopPlan, nil)
	if !errors.Is(err, selfupdate.ErrNoInstallRule) || !strings.Contains(err.Error(), "ssh -t deploy@203.0.113.7 sudo /usr/local/bin/selfupdate install acme/shop") {
		t.Fatalf("err = %v, want ErrNoInstallRule with the first-time command", err)
	}
	if len(logged) != 2 || logged[1] != "sudo: a password is required" {
		t.Fatalf("logged = %q", logged)
	}
}

// A server that answers needs nothing: Provision does not touch it.
func TestTarget_ProvisionLeavesAHealthyServerAlone(t *testing.T) {
	tgt, _ := selfupdate.NewTarget(selfupdate.TargetConfig{
		RootDir:   appWithServerMain(t),
		Probe:     func(string) (int, error) { return http.StatusOK, nil },
		Repo:      "acme/shop",
		ServerSSH: "deploy@203.0.113.7",
		RunSSH: func(string, []string, func(string)) error {
			t.Fatal("ssh must not run against a healthy server")
			return nil
		},
	})
	if err := tgt.Provision(shopPlan, nil); err != nil {
		t.Fatal(err)
	}
}
