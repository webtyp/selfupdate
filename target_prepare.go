package selfupdate

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"webtyp.com/deploy"
	"webtyp.com/lang"
)

// D47: DEPLOY prepares the server itself. A person gives the administrator's user and types the password once; it
// travels through the SSH command's standard input to sudo, and is never saved, logged or put in an argument.

// EnvServerAdmin is the project's .env key with the server's administrator user (the one that can use sudo).
// Configuration, not a secret: only its password is one, and that is kept nowhere.
const EnvServerAdmin = "SERVER_ADMIN"

var (
	// ErrServerAdminValue: SERVER_ADMIN must be one plain Unix user name other than root.
	ErrServerAdminValue = errors.New("selfupdate: the administrator must be one user name such as admin, not root")
	// ErrAdminPassword: sudo on the server did not take the password.
	ErrAdminPassword = errors.New("selfupdate: the server did not accept the password")
	// ErrNotAdmin: the password may be right, but that user cannot use sudo on the server.
	ErrNotAdmin = errors.New("selfupdate: that user is not an administrator of the server")
	// ErrNotPrepared: the server could not be prepared; the text is the last thing it said.
	ErrNotPrepared = errors.New("selfupdate: the server could not be prepared")
)

// What the server, or Tailscale in front of it, says when it does not let a connection in. saysTailnetDeny has two
// causes and Tailscale does not tell them apart, so that nobody can find out which users exist: its rules leave the user
// out, or they let every user of the server in and this one does not exist yet.
const (
	saysApprove     = "https://login.tailscale.com/" // the page where a person approves the connection
	saysTailnetDeny = "tailnet policy does not permit"
	saysNoUser      = "failed to look up local user"
	saysNoKey       = "Permission denied"

	saysWrongPassword = "incorrect password attempt"
	saysTryAgain      = "Sorry, try again"
	saysNotSudoer     = "is not in the sudoers file"

	sudoInEnglish = "LC_ALL=C" // sudo answers in the server's language otherwise, and nobody would understand it
)

// urlTailnetRules is where the owner of the Tailscale network says who enters where. A variable: it is data, not a
// text to translate.
var urlTailnetRules = saysApprove + "admin/acls"

// tailnetRule is the line of the Tailscale rules that lets a person of the network enter their own server as user.
// action is "accept" for the user that can only install the app, "check" (a person approves) for the administrator.
func tailnetRule(action, user string) string {
	return `{"action": "` + action + `", "src": ["autogroup:member"], "dst": ["autogroup:self"], "users": ["` + user + `"]},`
}

// serverReply is what one command answered. approveURL is set as soon as Tailscale asks for a person: the
// connection stays open behind it, waiting for the approval.
type serverReply struct {
	lines      []string
	approveURL string
	err        error
}

func (r serverReply) says(text string) bool { return r.lineWith(text) != "" }

func (r serverReply) lineWith(text string) string {
	for _, l := range r.lines {
		if strings.Contains(l, text) {
			return l
		}
	}
	return ""
}

func (r serverReply) last() string {
	if len(r.lines) == 0 {
		return ""
	}
	return r.lines[len(r.lines)-1]
}

// refused reports that the server is there but this user cannot enter: it does not exist, has no key or the Tailscale
// rules leave it out.
func (r serverReply) refused() bool {
	return r.err != nil && (r.says(saysNoUser) || r.says(saysNoKey) || r.says(saysTailnetDeny))
}

// ask runs command on dest and returns its answer, or at once when Tailscale asks a person to approve.
func (t *Target) ask(dest, command string) serverReply { return t.askSending(dest, command, nil) }

// askSending is ask with input as the command's standard input.
func (t *Target) askSending(dest, command string, input []byte) serverReply {
	var mu sync.Mutex
	var lines []string
	approve := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- t.cfg.RunSSH(dest, []string{command}, input, func(line string) {
			line = strings.TrimSpace(line)
			if line == "" {
				return
			}
			mu.Lock()
			lines = append(lines, line)
			mu.Unlock()
			if i := strings.Index(line, saysApprove); i >= 0 {
				select {
				case approve <- strings.Fields(line[i:])[0]:
				default:
				}
			}
		})
	}()
	select {
	case url := <-approve:
		return serverReply{approveURL: url}
	case err := <-done:
		mu.Lock()
		defer mu.Unlock()
		reply := serverReply{lines: lines, err: err}
		if err != nil {
			select {
			case reply.approveURL = <-approve:
			default:
			}
		}
		return reply
	}
}

// toCopy is a step that a person copies exactly as it is (deploy.Missing.Steps).
func toCopy(text string) lang.Text { return lang.Text("`" + text + "`") }

// notReached is the item for a connection that needs a person outside webtyp; nil when dest answered or refused.
func (t *Target) notReached(dest string, reply serverReply, approveItem lang.Text) *deploy.Missing {
	switch {
	case reply.approveURL != "":
		return &deploy.Missing{
			Item:  approveItem,
			Why:   lang.Text("Tailscale, the private network of the server, asks for it from time to time"),
			Steps: []lang.Text{lang.Text("Open this link and approve the connection:"), lang.Text(reply.approveURL)},
			Fix:   deploy.FixManual,
		}
	case reply.err != nil && !reply.refused():
		return &deploy.Missing{
			Item:  lang.Text("Server not reachable over SSH"),
			Why:   lang.Text(fmt.Sprintf("%s: %v: %s", dest, reply.err, reply.last())),
			Steps: []lang.Text{lang.Text("Check that the server is on and that this command enters without a password:"), toCopy("ssh " + dest)},
			Fix:   deploy.FixManual,
		}
	}
	return nil
}

// tailnetRuleSteps are how to add the rule that lets user in.
func tailnetRuleSteps(action, user string) []lang.Text {
	return []lang.Text{
		lang.Text("Open this page:"), lang.Text(urlTailnetRules),
		lang.Text("In the menu on the left, under «Access controls», open «JSON editor»"),
		lang.Text("Look for the `\"ssh\"` list in that text"),
		lang.Text("Paste this line inside the list, as its first one, without deleting the others, and save:"), toCopy(tailnetRule(action, user)),
	}
}

// checkPreparation reports the next thing needed to prepare the server for dest: who administers it, a way in for that
// person, and their password, whose Accept does the work. denied is what Tailscale said when it refused dest, "" when
// it did not: a user that exists and is refused lacks a rule, not a preparation.
func (t *Target) checkPreparation(dest, denied string) deploy.Missing {
	user, _, _ := strings.Cut(dest, "@")
	admin := t.serverAdmin()
	if admin == "" {
		return deploy.Missing{
			Item:   lang.Text("Administrator's user on the server"),
			Why:    lang.Text("DEPLOY enters with it once, to prepare the server. Saved as SERVER_ADMIN in the project's .env (not a secret)."),
			Steps:  []lang.Text{lang.Text("Type the user that can use sudo on the server (admin, for example)")},
			Fix:    deploy.FixInput,
			Accept: t.acceptServerAdmin,
		}
	}
	adminDest := t.adminDestination(admin)
	reply := t.ask(adminDest, "if id "+user+" >/dev/null 2>&1; then echo '"+lineHasUser+"'; fi")
	if m := t.notReached(adminDest, reply, lang.Text("Approve the administrator's connection to the server")); m != nil {
		return *m
	}
	if reply.says(saysTailnetDeny) {
		return deploy.Missing{
			Item: lang.Text("Administrator's user on the server"),
			Why:  lang.Text(adminDest + ": " + reply.lineWith(saysTailnetDeny)),
			Steps: append([]lang.Text{
				lang.Text("If that user does not exist on the server, type the right one"),
				lang.Text("If it exists, the Tailscale rules leave it out: add the rule below and type it again"),
			}, tailnetRuleSteps("check", admin)...),
			Fix:    deploy.FixInput,
			Accept: t.acceptServerAdmin,
		}
	}
	if reply.refused() {
		return deploy.Missing{
			Item:  lang.Text("The server does not know this computer's SSH key"),
			Why:   lang.Text(adminDest + ": " + reply.last()),
			Steps: []lang.Text{lang.Text("Run in a terminal:"), toCopy("ssh-copy-id " + adminDest)},
			Fix:   deploy.FixManual,
		}
	}
	if denied != "" && reply.says(lineHasUser) {
		return deploy.Missing{
			Item:  lang.Text("Allow this computer in the Tailscale rules"),
			Why:   lang.Text(dest + ": " + denied),
			Steps: tailnetRuleSteps("accept", user),
			Fix:   deploy.FixManual,
		}
	}
	return deploy.Missing{
		Item: lang.Text("Administrator's password on the server"),
		Why:  lang.Text("With it DEPLOY prepares the server, once: it creates the deploy user, installs the signed selfupdate program and lets that user install this app, nothing else"),
		Steps: []lang.Text{
			lang.Text("Type the password that sudo asks for. It goes straight to the server and is not saved anywhere"),
		},
		Fix:    deploy.FixInput,
		Secret: true,
		Accept: t.acceptAdminPassword,
	}
}

func (t *Target) serverAdmin() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.admin
}

func (t *Target) acceptServerAdmin(value string) error {
	value = strings.TrimSpace(value)
	if !validUser(value) {
		return ErrServerAdminValue
	}
	if t.cfg.SaveServerAdmin != nil {
		if err := t.cfg.SaveServerAdmin(value); err != nil {
			return err
		}
	}
	t.mu.Lock()
	t.admin = value
	t.mu.Unlock()
	return nil
}

// adminDestination is the same server entered as its administrator.
func (t *Target) adminDestination(admin string) string {
	_, host, _ := strings.Cut(t.sshDestination(), "@")
	return admin + "@" + host
}

// acceptAdminPassword prepares the server: sudo reads the password from the standard input and runs the signed
// installer of selfupdate, which ends in CommandAllowInstall.
func (t *Target) acceptAdminPassword(password string) error {
	password = strings.TrimRight(password, "\r\n")
	if password == "" || strings.ContainsAny(password, "\r\n") {
		return ErrAdminPassword
	}
	user, _, _ := strings.Cut(t.sshDestination(), "@")
	dest := t.adminDestination(t.serverAdmin())
	reply := serverReply{}
	reply.err = t.cfg.RunSSH(dest, []string{prepareCommand(user, t.cfg.Repo, t.publisher())}, []byte(password+"\n"), func(line string) {
		if line = strings.TrimSpace(line); line != "" {
			t.cfg.Log(line)
			reply.lines = append(reply.lines, line)
		}
	})
	switch {
	case reply.err == nil:
		return nil
	case reply.says(saysNotSudoer):
		return ErrNotAdmin
	case reply.says(saysWrongPassword), reply.says(saysTryAgain):
		return ErrAdminPassword
	}
	return fmt.Errorf("%w: %s (%v)", ErrNotPrepared, reply.last(), reply.err)
}

// prepareCommand is the shell line that prepares the server for user to install repo. -k makes sudo always read the
// password, and the script closes its input first: if sudo needed none, the password must not become a command.
func prepareCommand(user, repo, publisher string) string {
	script := "exec </dev/null\n" + InstallScriptSh()
	return sudoInEnglish + " sudo -k -S -p '' /bin/bash -c '" + strings.ReplaceAll(script, "'", `'\''`) + "' " +
		binaryName + " " + CommandAllowInstall + " " + user + " " + repo + publisher
}

// publisher is the last argument of CommandAllowInstall, "" when GitHub builds the versions.
func (t *Target) publisher() string {
	if t.cfg.Direct == nil {
		return ""
	}
	return " " + t.cfg.Direct.Publisher
}
