package tests

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"webtyp.com/selfupdate"
	"webtyp.com/update"
)

// installer repeats `selfupdate install` on one server, whose engine and folder last from one run to the next.
type installer struct {
	t    *testing.T
	root string
	eng  *fakeEngine
	clk  *clock
}

func (i installer) install(version, lanAddress string) (selfupdate.State, error) {
	i.t.Helper()
	i.clk.Sleep(time.Minute)
	return selfupdate.Install(selfupdate.InstallConfig{
		Repo: appRepo, Root: i.root, GitHubToken: "gh", DNSToken: "dns", LANAddress: lanAddress,
		Releases:           keylessRelease(i.t, version, "app-signed"),
		SupervisorReleases: supervisorRelease(supervisorRef, "signed"),
		VerifyRelease:      func([]byte, []byte, update.Workflow, string) error { return nil },
		Engine:             func(string) selfupdate.Engine { return i.eng },
		Up: func(_ string, services ...string) error {
			i.eng.calls = append(i.eng.calls, strings.TrimSpace("up "+strings.Join(services, " ")))
			return nil
		},
		Chown: func(string, int, int) error { return nil },
		Wait:  3 * time.Second,
		Every: time.Second,
		Now:   i.clk.Now,
		Sleep: i.clk.Sleep,
	})
}

func (i installer) read(name string) string {
	i.t.Helper()
	b, err := os.ReadFile(filepath.Join(i.root, "acme-shop", name))
	if err != nil {
		i.t.Fatal(err)
	}
	return string(b)
}

// steps are the engine's calls without the image they name.
func (i installer) steps() []string {
	var out []string
	for _, c := range i.eng.calls {
		if strings.HasPrefix(c, "up") || strings.HasPrefix(c, "service_healthy") {
			out = append(out, c)
			continue
		}
		name, _, _ := strings.Cut(c, " ")
		out = append(out, name)
	}
	return out
}

func newInstaller(t *testing.T) installer {
	t.Helper()
	i := installer{t: t, root: t.TempDir(), eng: &fakeEngine{healthy: true}, clk: &clock{}}
	if st, err := i.install("v1.0.0", "192.168.1.10"); err != nil || st.Version != "v1.0.0" {
		t.Fatalf("first install: %+v, %v", st, err)
	}
	i.eng.calls = nil
	return i
}

// Repeating install with a newer version copies the database before anything changes, and keeps the server's address.
func TestReinstall_NewerVersionCopiesTheDatabaseFirst(t *testing.T) {
	i := newInstaller(t)
	st, err := i.install("v1.1.0", "")
	if err != nil || st.Version != "v1.1.0" || st.PreviousVersion != "v1.0.0" {
		t.Fatalf("install: %+v, %v", st, err)
	}
	want := []string{"up db", "service_healthy db", "backup", "pull", "migrate", "switch", "healthy", "up", "healthy"}
	if got := i.steps(); !slices.Equal(got, want) {
		t.Fatalf("steps = %q\nwant    %q", got, want)
	}
	if env := i.read(selfupdate.FileEnv); !strings.Contains(env, "LAN_ADDRESS=192.168.1.10\n") {
		t.Fatalf(".env lost the server's address:\n%s", env)
	}
}

// A version that does not answer is taken back, and repeating install does not try it again on the staff.
func TestReinstall_VersionThatFailsIsTakenBackOnce(t *testing.T) {
	i := newInstaller(t)
	compose := i.read(selfupdate.FileCompose)
	i.eng.healthy = false
	st, err := i.install("v1.1.0", "")
	if !errors.Is(err, selfupdate.ErrUnhealthy) || st.Version != "v1.0.0" {
		t.Fatalf("install: %+v, %v; want ErrUnhealthy and v1.0.0", st, err)
	}
	switches := 0
	for _, s := range i.steps() {
		if s == "switch" {
			switches++
		}
	}
	if switches != 2 {
		t.Fatalf("steps = %q, want a switch to the new version and one back", i.steps())
	}
	if i.read(selfupdate.FileCompose) != compose {
		t.Fatal("compose.yaml is not the one of the running version")
	}

	i.eng.healthy, i.eng.calls = true, nil
	if _, err := i.install("v1.1.0", ""); !errors.Is(err, selfupdate.ErrFailedBefore) || slices.Contains(i.steps(), "switch") {
		t.Fatalf("second try: %v, steps %q; want ErrFailedBefore and no switch", err, i.steps())
	}
	if st, err := i.install("v1.2.0", ""); err != nil || st.Version != "v1.2.0" {
		t.Fatalf("the fixed version: %+v, %v", st, err)
	}
}

// The version that already runs is not migrated or switched: install only starts what is stopped.
func TestReinstall_SameVersionTouchesNoData(t *testing.T) {
	i := newInstaller(t)
	st, err := i.install("v1.0.0", "192.168.1.20")
	if err != nil || st.Version != "v1.0.0" {
		t.Fatalf("install: %+v, %v", st, err)
	}
	if got, want := i.steps(), []string{"up db", "service_healthy db", "up", "healthy"}; !slices.Equal(got, want) {
		t.Fatalf("steps = %q, want %q", got, want)
	}
	if env := i.read(selfupdate.FileEnv); !strings.Contains(env, "LAN_ADDRESS=192.168.1.20\n") {
		t.Fatalf(".env does not have the new address:\n%s", env)
	}
}

// What DEPLOY sends through the SSH input arrives whole, and an unknown line is refused without repeating it.
func TestInstallInput_TravelsAndNeverShowsAValue(t *testing.T) {
	sent := selfupdate.InstallInput{GitHubToken: "ghp_a=b", DNSToken: "dns", LANAddress: "192.168.1.10"}
	raw, err := sent.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := selfupdate.ReadInstallInput(strings.NewReader(string(raw))); err != nil || got != sent {
		t.Fatalf("got %+v, %v; want %+v", got, err, sent)
	}
	if got, err := selfupdate.ReadInstallInput(strings.NewReader("")); err != nil || got != (selfupdate.InstallInput{}) {
		t.Fatalf("no input: %+v, %v", got, err)
	}
	if _, err := selfupdate.ReadInstallInput(strings.NewReader("ghp_secret\n")); !errors.Is(err, selfupdate.ErrInstallInput) || strings.Contains(err.Error(), "ghp_secret") {
		t.Fatalf("a bare token: %v, want ErrInstallInput without the value", err)
	}
	if _, err := (selfupdate.InstallInput{DNSToken: "a\nGITHUB_TOKEN=b"}).Encode(); !errors.Is(err, selfupdate.ErrInstallInput) {
		t.Fatalf("a value with a line break: %v, want ErrInstallInput", err)
	}
}
