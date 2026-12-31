package tests

import (
	"errors"
	"net/http"
	"net/http/httptest"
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

const (
	testHost     = "deploy@203.0.113.7"
	typedInstall = "LC_ALL=C sudo -n " + selfupdate.BinPath + " " + selfupdate.CommandInstall + " acme/shop"
	typedReceive = "LC_ALL=C sudo -n " + selfupdate.BinPath + " " + selfupdate.CommandReceive + " acme/shop"
)

// fakeServer answers what a server says over SSH: to Check, the lines of check; to each install, the next of installs.
type fakeServer struct {
	check    []string
	checkErr error
	installs []serverAnswer
	ran      []string // each install's command line
	inputs   []string // what each install received through its standard input
}

type serverAnswer struct {
	lines []string
	err   error
}

func (s *fakeServer) run(host string, args []string, input []byte, line func(string)) error {
	command := strings.Join(args, " ")
	answer := serverAnswer{s.check, s.checkErr}
	if command == typedInstall || command == typedReceive {
		answer = s.installs[len(s.ran)]
		s.ran = append(s.ran, host+" "+command)
		s.inputs = append(s.inputs, string(input))
	}
	for _, l := range answer.lines {
		line(l)
	}
	return answer.err
}

// fakeDNSMaker stands for goflare's maker: made counts the tokens it created.
type fakeDNSMaker struct{ made int }

func (*fakeDNSMaker) ID() deploy.MakerID { return "fake.DNSToken" }
func (*fakeDNSMaker) Check(deploy.Plan, deploy.Secret) ([]deploy.Missing, error) {
	return nil, nil
}
func (m *fakeDNSMaker) Make(deploy.Plan, deploy.Secret) (string, error) {
	m.made++
	return "dns-secret", nil
}

func targetOf(t *testing.T, s *fakeServer, change func(*selfupdate.TargetConfig)) *selfupdate.Target {
	t.Helper()
	cfg := selfupdate.TargetConfig{RootDir: appWithServerMain(t), Repo: "acme/shop", ServerSSH: testHost, RunSSH: s.run,
		CheckGitHubToken: func(_, token string) error {
			if token != "gh-secret" {
				return selfupdate.ErrGitHubToken
			}
			return nil
		}}
	if change != nil {
		change(&cfg)
	}
	tgt, err := selfupdate.NewTarget(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return tgt
}

func exit1(lines ...string) serverAnswer { return serverAnswer{lines, errors.New("exit status 1")} }

// Without SERVER_SSH, DEPLOY asks for it once (not a secret) and saves it.
func TestTarget_AsksForTheServerSSHAndSavesIt(t *testing.T) {
	var saved string
	tgt := targetOf(t, &fakeServer{}, func(c *selfupdate.TargetConfig) {
		c.ServerSSH, c.SaveServerSSH = "", func(v string) error { saved = v; return nil }
	})
	missing, err := tgt.Check(shopPlan, nil)
	if err != nil || len(missing) != 1 || missing[0].Fix != deploy.FixInput || missing[0].Secret {
		t.Fatalf("want the SSH address (input, not secret), got %+v, %v", missing, err)
	}
	for _, bad := range []string{"-oProxyCommand=evil", "deploy@-oProxyCommand=evil", "server-alias", "root@203.0.113.7", "deploy@a b"} {
		if err := missing[0].Accept(bad); !errors.Is(err, selfupdate.ErrServerSSHValue) {
			t.Fatalf("Accept(%q) = %v, want ErrServerSSHValue", bad, err)
		}
	}
	if err := missing[0].Accept(" " + testHost + " "); err != nil || saved != testHost {
		t.Fatalf("Accept: err = %v, saved = %q", err, saved)
	}
	if missing, err = tgt.Check(shopPlan, nil); err != nil || len(missing) != 0 {
		t.Fatalf("after it is saved: %+v, %v", missing, err)
	}
}

// What only a person can fix is named before the version is built, not after.
func TestTarget_CheckNamesWhatTheServerLacks(t *testing.T) {
	unreachable := &fakeServer{check: []string{"ssh: connect to host: timed out"}, checkErr: errors.New("exit status 255")}
	missing, err := targetOf(t, unreachable, nil).Check(shopPlan, nil)
	if err != nil || len(missing) != 1 || missing[0].Fix != deploy.FixManual || !strings.Contains(string(missing[0].Why), "timed out") {
		t.Fatalf("server off: %+v, %v", missing, err)
	}

	noRepo := func(c *selfupdate.TargetConfig) { c.Repo = "" }
	missing, err = targetOf(t, &fakeServer{}, noRepo).Check(shopPlan, nil)
	if err != nil || len(missing) != 1 || missing[0].Fix != deploy.FixManual {
		t.Fatalf("no GitHub repository: %+v, %v", missing, err)
	}
}

// A new server needs a GitHub token that can really download the app; one that already runs it keeps its own.
func TestTarget_CheckAsksForTheGitHubTokenOnlyForANewServer(t *testing.T) {
	stored := "too-weak"
	withToken := func(c *selfupdate.TargetConfig) {
		c.GitHubToken = func() (string, error) { return stored, nil }
		c.SaveGitHubToken = func(v string) error { stored = v; return nil }
	}
	tgt := targetOf(t, &fakeServer{check: []string{"selfupdate-check: app not installed"}}, withToken)
	missing, err := tgt.Check(shopPlan, nil)
	if err != nil || len(missing) != 1 || missing[0].Fix != deploy.FixInput || !missing[0].Secret {
		t.Fatalf("new server: %+v, %v", missing, err)
	}
	if err := missing[0].Accept("other"); !errors.Is(err, selfupdate.ErrGitHubToken) || stored != "too-weak" {
		t.Fatalf("a token without the permissions: %v, stored %q", err, stored)
	}
	if err := missing[0].Accept("gh-secret\n"); err != nil || stored != "gh-secret" {
		t.Fatalf("Accept: %v", err)
	}
	if missing, err = tgt.Check(shopPlan, nil); err != nil || len(missing) != 0 {
		t.Fatalf("with the token: %+v, %v", missing, err)
	}

	stored = ""
	if missing, err = targetOf(t, &fakeServer{}, withToken).Check(shopPlan, nil); err != nil || len(missing) != 0 {
		t.Fatalf("installed server: %+v, %v", missing, err)
	}
}

// A server that has its keys gets none; the install is the one command line its sudo rule allows.
func TestTarget_InstallVersionSendsNoKeyToAServerThatHasThem(t *testing.T) {
	server := &fakeServer{installs: []serverAnswer{{lines: []string{"updating v1.0.0 → v1.1.0", "v1.1.0", "app healthy on v1.1.0"}}}}
	maker := &fakeDNSMaker{}
	var logged []string
	tgt := targetOf(t, server, func(c *selfupdate.TargetConfig) {
		c.DNSTokenMaker = maker
		c.LANAddress = "192.168.1.10"
		c.Log = func(a ...any) { logged = append(logged, a[0].(string)) }
	})
	if err := tgt.InstallVersion(shopPlan, "v1.1.0"); err != nil {
		t.Fatal(err)
	}
	if len(server.ran) != 1 || server.ran[0] != testHost+" "+typedInstall || server.inputs[0] != "LAN_ADDRESS=192.168.1.10\n" || maker.made != 0 {
		t.Fatalf("ran %q with input %q, tokens made %d", server.ran, server.inputs, maker.made)
	}
	if len(logged) != 4 || logged[1] != "updating v1.0.0 → v1.1.0" {
		t.Fatalf("logged = %q", logged)
	}
}

// A new server says which key it lacks and gets each through the command's input, never in its arguments or the log.
func TestTarget_InstallVersionHandsANewServerItsKeys(t *testing.T) {
	server := &fakeServer{installs: []serverAnswer{
		exit1(selfupdate.ErrNoGitHubToken.Error()),
		exit1(selfupdate.ErrNoDNSToken.Error()),
		{lines: []string{"v1.1.0"}},
	}}
	maker := &fakeDNSMaker{}
	var logged strings.Builder
	tgt := targetOf(t, server, func(c *selfupdate.TargetConfig) {
		c.GitHubToken = func() (string, error) { return "gh-secret", nil }
		c.DNSTokenMaker = maker
		c.Log = func(a ...any) { logged.WriteString(a[0].(string)); logged.WriteString("\n") }
	})
	if err := tgt.InstallVersion(shopPlan, "v1.1.0"); err != nil {
		t.Fatal(err)
	}
	if server.inputs[2] != "GITHUB_TOKEN=gh-secret\nDNS_TOKEN=dns-secret\n" || maker.made != 1 {
		t.Fatalf("inputs %q, tokens made %d", server.inputs, maker.made)
	}
	if shown := strings.Join(server.ran, "\n") + logged.String(); strings.Contains(shown, "-secret") {
		t.Fatalf("a key is visible: %s", shown)
	}
}

// A computer that builds its own versions sends them; it never asks the server to download, nor hands it a key.
func TestTarget_DirectSendsTheVersionItBuilt(t *testing.T) {
	key, err := selfupdate.EncodePublisher(newPublisher(t).public)
	if err != nil {
		t.Fatal(err)
	}
	direct := func(c *selfupdate.TargetConfig) {
		c.Direct = &selfupdate.Direct{Publisher: key, Package: func(v string) ([]byte, error) { return []byte("package of " + v), nil }}
	}
	server := &fakeServer{installs: []serverAnswer{{lines: []string{"image complete", "v1.1.0"}}, exit1(selfupdate.ErrNotNewer.Error()), exit1("sudo: a password is required")}}
	tgt := targetOf(t, server, direct)
	if !tgt.Ready(shopPlan) {
		t.Fatal("a server that lacks nothing is ready")
	}
	if err := tgt.InstallVersion(shopPlan, "v1.1.0"); err != nil {
		t.Fatal(err)
	}
	if server.ran[0] != testHost+" "+typedReceive || server.inputs[0] != "package of v1.1.0" {
		t.Fatalf("ran %q with %q", server.ran, server.inputs)
	}
	if err := tgt.InstallVersion(shopPlan, "v1.1.0"); !errors.Is(err, selfupdate.ErrNotInstalled) || !strings.Contains(err.Error(), selfupdate.ErrNotNewer.Error()) {
		t.Fatalf("a refused version: %v", err)
	}
	if err := tgt.InstallVersion(shopPlan, "v1.1.0"); !errors.Is(err, selfupdate.ErrNoInstallRule) {
		t.Fatalf("a server that is not prepared: %v", err)
	}

	for line, want := range map[string]deploy.Fix{
		"selfupdate-check: this computer may not send versions": deploy.FixInput, // the administrator adds its key
		"selfupdate-check: no sudo rule":                        deploy.FixInput,
		"selfupdate-check: app not installed":                   deploy.FixManual, // the first version comes from GitHub
	} {
		tgt := targetOf(t, &fakeServer{check: []string{line}}, direct)
		if missing, err := tgt.Check(shopPlan, nil); err != nil || len(missing) != 1 || missing[0].Fix != want || tgt.Ready(shopPlan) {
			t.Errorf("%s: %+v, %v", line, missing, err)
		}
	}

	_, err = selfupdate.NewTarget(selfupdate.TargetConfig{RootDir: t.TempDir(), Direct: &selfupdate.Direct{Publisher: "x' ; reboot"}})
	if !errors.Is(err, selfupdate.ErrPublisher) {
		t.Fatalf("a key that is not one reaches no command line: %v", err)
	}
}

// «Installed» is said only of the version the server confirms.
func TestTarget_InstallVersionTellsWhyItIsNotInstalled(t *testing.T) {
	cases := []struct {
		name   string
		answer serverAnswer
		want   error
		says   string
	}{
		{"taken back", exit1("updating v1.0.0 → v1.1.0", selfupdate.ErrUnhealthy.Error()), selfupdate.ErrNotInstalled, "did not become healthy"},
		{"another version", serverAnswer{lines: []string{"v1.0.0"}}, selfupdate.ErrNotInstalled, "it runs v1.0.0"},
		{"no sudo rule", exit1("sudo: a password is required"), selfupdate.ErrNoInstallRule, "DEPLOY"},
		{"no GitHub token anywhere", exit1(selfupdate.ErrNoGitHubToken.Error()), selfupdate.ErrNoGitHubToken, "DEPLOY"},
	}
	for _, c := range cases {
		err := targetOf(t, &fakeServer{installs: []serverAnswer{c.answer}}, nil).InstallVersion(shopPlan, "v1.1.0")
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: err = %v, want %v saying %q", c.name, err, c.want, c.says)
		}
	}
}

func TestGitHub_CheckServerToken(t *testing.T) {
	cases := []struct {
		scopes string
		status int
		want   error
	}{
		{"read:packages, repo", http.StatusOK, nil},
		{"repo, write:packages", http.StatusOK, nil},
		{"repo", http.StatusOK, selfupdate.ErrGitHubToken},
		{"", http.StatusOK, selfupdate.ErrGitHubToken}, // fine-grained: the image registry refuses it
		{"read:packages", http.StatusNotFound, selfupdate.ErrGitHubToken},
		{"repo, read:packages", http.StatusBadGateway, selfupdate.ErrGitHubStatus},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-OAuth-Scopes", c.scopes)
			w.WriteHeader(c.status)
		}))
		err := selfupdate.GitHub{Repo: "acme/shop", Token: "t", API: srv.URL}.CheckServerToken()
		srv.Close()
		if !errors.Is(err, c.want) {
			t.Errorf("scopes %q, status %d: %v, want %v", c.scopes, c.status, err, c.want)
		}
	}
}

// The question goes by the command the server already allows; one that cannot answer is never taken for a version.
func TestTarget_RunningVersion(t *testing.T) {
	for name, c := range map[string]struct {
		answer serverAnswer
		want   string
	}{
		"it says it":             {serverAnswer{lines: []string{"v1.2.0"}}, "v1.2.0"},
		"an older selfupdate":    {exit1("selfupdate: the version sent is not valid: manifest.txt"), ""},
		"something else, exit 0": {serverAnswer{lines: []string{"Last login: today"}}, ""},
		"nothing installed":      {serverAnswer{lines: []string{""}}, ""},
	} {
		server := &fakeServer{installs: []serverAnswer{c.answer}}
		got, err := targetOf(t, server, nil).RunningVersion(shopPlan)
		if got != c.want || (c.want == "") != errors.Is(err, selfupdate.ErrNoRunningVersion) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
		if len(server.ran) != 1 || server.ran[0] != testHost+" "+typedReceive {
			t.Errorf("%s: it ran %q", name, server.ran)
		}
	}
}
