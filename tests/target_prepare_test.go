package tests

import (
	"errors"
	"strings"
	"testing"

	"webtyp.com/deploy"
	"webtyp.com/selfupdate"
)

const (
	testAdmin     = "boss@203.0.113.7"
	typedPassword = "pass word$1"
	approveURL    = "https://login.tailscale.com/a/1a2b3c"
)

// newServer is a server DEPLOY never prepared: deploy enters only after the administrator's password was accepted.
type newServer struct {
	deployEnters serverAnswer // what entering as deploy answers before that
	adminEnters  serverAnswer
	prepares     serverAnswer
	prepared     bool
	commands     []string
	inputs       []string
}

func (s *newServer) run(host string, args []string, input []byte, line func(string)) error {
	command := strings.Join(args, " ")
	answer := s.deployEnters
	switch {
	case host == testAdmin && !strings.Contains(command, "sudo"):
		answer = s.adminEnters
	case host == testAdmin:
		s.commands, s.inputs = append(s.commands, command), append(s.inputs, string(input))
		answer = s.prepares
		s.prepared = answer.err == nil
	case s.prepared:
		answer = serverAnswer{lines: []string{"selfupdate-check: app not installed"}}
	}
	for _, l := range answer.lines {
		line(l)
	}
	return answer.err
}

func (s *newServer) target(t *testing.T, change func(*selfupdate.TargetConfig)) *selfupdate.Target {
	return targetOf(t, nil, func(c *selfupdate.TargetConfig) {
		c.RunSSH, c.ServerAdmin = s.run, "boss"
		if change != nil {
			change(c)
		}
	})
}

func onlyMissing(t *testing.T, tgt *selfupdate.Target) deploy.Missing {
	t.Helper()
	missing, err := tgt.Check(shopPlan, nil)
	if err != nil || len(missing) != 1 {
		t.Fatalf("want one thing missing, got %+v, %v", missing, err)
	}
	return missing[0]
}

// A server without the user, the program or the permission is prepared from DEPLOY: who administers it, then the
// password, once. The password goes to sudo's standard input and nowhere else.
func TestTarget_PreparesANewServerWithTheAdministratorsPassword(t *testing.T) {
	notReady := map[string]serverAnswer{
		"no user (Tailscale)": exit1(`tailscale: failed to look up local user "deploy" `, "deploy@203.0.113.7: Permission denied (none)."),
		"no user (Tailscale, every user of the server allowed)": exit1(`tailscale: tailnet policy does not permit you to SSH as user "deploy"`, "Connection closed by 203.0.113.7 port 22"),
		"no key (sshd)": exit1("deploy@203.0.113.7: Permission denied (publickey)."),
		"no program":    {lines: []string{"selfupdate-check: no program", "selfupdate-check: no sudo rule", "selfupdate-check: app not installed"}},
		"no permission": {lines: []string{"selfupdate-check: no sudo rule"}},
	}
	for name, answer := range notReady {
		t.Run(name, func(t *testing.T) {
			server := &newServer{deployEnters: answer, prepares: serverAnswer{lines: []string{"Downloading selfupdate"}}}
			var saved string
			var logged strings.Builder
			tgt := server.target(t, func(c *selfupdate.TargetConfig) {
				c.ServerAdmin, c.SaveServerAdmin = "", func(v string) error { saved = v; return nil }
				c.Log = func(a ...any) { logged.WriteString(a[0].(string)); logged.WriteString("\n") }
			})

			who := onlyMissing(t, tgt)
			if who.Fix != deploy.FixInput || who.Secret {
				t.Fatalf("first the administrator's user, got %+v", who)
			}
			for _, bad := range []string{"root", "-oProxyCommand=evil", "a b", ""} {
				if err := who.Accept(bad); !errors.Is(err, selfupdate.ErrServerAdminValue) {
					t.Fatalf("administrator %q: %v", bad, err)
				}
			}
			if err := who.Accept("boss\n"); err != nil || saved != "boss" {
				t.Fatalf("Accept: %v, saved %q", err, saved)
			}

			password := onlyMissing(t, tgt)
			if password.Fix != deploy.FixInput || !password.Secret {
				t.Fatalf("then the password, masked, got %+v", password)
			}
			if err := password.Accept(typedPassword); err != nil {
				t.Fatal(err)
			}
			if len(server.inputs) != 1 || server.inputs[0] != typedPassword+"\n" {
				t.Fatalf("sudo received %q", server.inputs)
			}
			if !strings.HasSuffix(server.commands[0], "selfupdate allow-install deploy acme/shop") {
				t.Fatalf("the administrator ran %q", server.commands[0])
			}
			if strings.Contains(server.commands[0]+logged.String(), typedPassword) || !strings.Contains(logged.String(), "Downloading") {
				t.Fatalf("the password is visible, or the progress is not: %s", logged.String())
			}
			if missing, err := tgt.Check(shopPlan, nil); err != nil || len(missing) != 0 {
				t.Fatalf("a prepared server lacks nothing, got %+v, %v", missing, err)
			}
		})
	}
}

// What comes after the password is already in the list, so a person sees how much is left.
func TestTarget_CheckListsTheGitHubTokenAfterThePassword(t *testing.T) {
	server := &newServer{deployEnters: exit1("Permission denied (publickey).")}
	missing, err := server.target(t, func(c *selfupdate.TargetConfig) {
		c.SaveGitHubToken = func(string) error { return nil }
	}).Check(shopPlan, nil)
	if err != nil || len(missing) != 2 || !missing[0].Secret || !missing[1].Secret {
		t.Fatalf("want the password and the GitHub token, got %+v, %v", missing, err)
	}
}

func TestTarget_PasswordTheServerRefuses(t *testing.T) {
	cases := []struct {
		answer serverAnswer
		want   error
	}{
		{exit1("Sorry, try again.", "sudo: no password was provided", "sudo: 1 incorrect password attempt"), selfupdate.ErrAdminPassword},
		{exit1("boss is not in the sudoers file."), selfupdate.ErrNotAdmin},
		{exit1("cosign does not match its pinned sha256"), selfupdate.ErrNotPrepared},
	}
	for _, c := range cases {
		server := &newServer{deployEnters: exit1("Permission denied (publickey)."), prepares: c.answer}
		if err := onlyMissing(t, server.target(t, nil)).Accept("typed"); !errors.Is(err, c.want) {
			t.Errorf("%v: err = %v, want %v", c.answer.lines, err, c.want)
		}
	}
	server := &newServer{deployEnters: exit1("Permission denied (publickey).")}
	if err := onlyMissing(t, server.target(t, nil)).Accept("two\nlines"); !errors.Is(err, selfupdate.ErrAdminPassword) || len(server.commands) != 0 {
		t.Errorf("a password of two lines reached the server: %v, %q", err, server.commands)
	}
}

// What only a person can open is a step with its link or command, never a wait without explanation.
func TestTarget_CheckSaysHowToLetThisComputerIn(t *testing.T) {
	refused := exit1("deploy@203.0.113.7: Permission denied (publickey).")
	cases := []struct {
		name   string
		server *newServer
		step   string
	}{
		{"rules of the tailnet", &newServer{deployEnters: exit1(`tailscale: tailnet policy does not permit you to SSH as user "deploy"`, "Permission denied (none)."), adminEnters: serverAnswer{lines: []string{"selfupdate-check: user exists"}}}, "`" + `{"action": "accept", "src": ["autogroup:member"], "dst": ["autogroup:self"], "users": ["deploy"]},` + "`"},
		{"administrator without key", &newServer{deployEnters: refused, adminEnters: exit1("boss@203.0.113.7: Permission denied (publickey).")}, "`ssh-copy-id " + testAdmin + "`"},
		{"server off", &newServer{deployEnters: exit1("ssh: connect to host 203.0.113.7 port 22: No route to host")}, "`ssh " + testHost + "`"},
	}
	for _, c := range cases {
		m := onlyMissing(t, c.server.target(t, nil))
		if m.Fix != deploy.FixManual || string(m.Steps[len(m.Steps)-1]) != c.step {
			t.Errorf("%s: %+v, want the step %q", c.name, m, c.step)
		}
	}
}

// Tailscale gives one answer for a user that does not exist and for one its rules leave out: the administrator is typed
// again, with the rule to add at hand.
func TestTarget_AnAdministratorTailscaleRefusesIsTypedAgain(t *testing.T) {
	server := &newServer{
		deployEnters: exit1("Permission denied (publickey)."),
		adminEnters:  exit1(`tailscale: tailnet policy does not permit you to SSH as user "boss"`),
	}
	m := onlyMissing(t, server.target(t, nil))
	if m.Fix != deploy.FixInput || m.Secret || m.Accept("boss") != nil {
		t.Fatalf("want the administrator's user again, got %+v", m)
	}
	if last := string(m.Steps[len(m.Steps)-1]); !strings.Contains(last, `"action": "check"`) || !strings.Contains(last, `"boss"`) {
		t.Fatalf("want the rule for the administrator, got %q", last)
	}
}

// Tailscale holds the connection until a person approves it: Check answers at once with the link.
func TestTarget_CheckDoesNotWaitForTheApprovalOfTailscale(t *testing.T) {
	for _, held := range []string{testHost, testAdmin} {
		release := make(chan struct{})
		tgt := (&newServer{}).target(t, func(c *selfupdate.TargetConfig) {
			c.RunSSH = func(host string, _ []string, _ []byte, line func(string)) error {
				if host == held {
					line("# Tailscale SSH requires an additional check.")
					line("# To authenticate, visit: " + approveURL)
					<-release
					return nil
				}
				line("Permission denied (none).")
				return errors.New("exit status 255")
			}
		})
		m := onlyMissing(t, tgt)
		if m.Fix != deploy.FixManual || string(m.Steps[1]) != approveURL {
			t.Errorf("%s: want the approval link, got %+v", held, m)
		}
		close(release)
	}
}
