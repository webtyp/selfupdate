package selfupdate

import (
	"errors"
	"fmt"
	"strings"

	"webtyp.com/deploy"
	"webtyp.com/lang"
	"webtyp.com/update"
)

// ErrNoRunningVersion: the server did not say which version it runs.
var ErrNoRunningVersion = errors.New("the server did not say which version it runs")

// commandAddRemote creates the GitHub repository of a project that has none. A variable: a command is not translated.
var commandAddRemote = "gonew add-remote <path> --owner <owner>"

// urlNewGitHubToken opens the form of a new token with its permissions chosen; the description goes at the end.
var urlNewGitHubToken = "https://github.com/settings/tokens/new?scopes=repo,read:packages&description="

// serverCheck is the shell line Check runs on the server without root: it changes nothing and prints what is missing.
func (t *Target) serverCheck(app string) string {
	needs, publisher := InstallCommand(t.cfg.Repo), ""
	if t.cfg.Direct != nil {
		needs = ReceiveCommand(t.cfg.Repo)
		publisher = "; grep -qxF '" + t.cfg.Direct.Publisher + "' " + publishersFile(DirPublishers, t.cfg.Repo) +
			" 2>/dev/null || echo '" + lineNoKey + "'"
	}
	return "test -x " + BinPath + " || echo '" + lineNoProgram + "'; " +
		"sudo -n -l " + needs + " >/dev/null 2>&1 || echo '" + lineNoRule + "'; " +
		"test -d " + AppDir(app) + " || echo '" + lineNoApp + "'" + publisher
}

// Ready reports whether the server answers and lacks nothing to get the next version this way: no person has to do
// anything.
func (t *Target) Ready(p deploy.Plan) bool {
	host := t.sshDestination()
	if host == "" || !validRepo(t.cfg.Repo) || !validName(p.Name) {
		return false
	}
	reply := t.ask(host, t.serverCheck(p.Name))
	return reply.err == nil && reply.approveURL == "" && len(reply.lines) == 0
}

// checkServer reports what only a person can give before a version can be installed, so nobody waits for the whole
// build to hear it at the end.
func (t *Target) checkServer(p deploy.Plan) ([]deploy.Missing, error) {
	host := t.sshDestination()
	if host == "" {
		return []deploy.Missing{{
			Item:   lang.Text("Server SSH address"),
			Why:    lang.Text("DEPLOY installs and updates the server over SSH, with your own SSH key. Saved as SERVER_SSH in the project's .env (not a secret)."),
			Steps:  []lang.Text{lang.Text("Type user@server, e.g. deploy@203.0.113.7. The user can be new: DEPLOY creates it")},
			Fix:    deploy.FixInput,
			Accept: t.acceptServerSSH,
		}}, nil
	}
	if !validRepo(t.cfg.Repo) {
		return []deploy.Missing{{
			Item:  lang.Text("GitHub repository of the project"),
			Why:   lang.Text("The server downloads each version from it"),
			Steps: []lang.Text{lang.Text("Publish the project on GitHub:"), toCopy(commandAddRemote)},
			Fix:   deploy.FixManual,
		}}, nil
	}

	reply := t.ask(host, t.serverCheck(p.Name))
	if m := t.notReached(host, reply, lang.Text("Approve this computer's connection to the server")); m != nil {
		return []deploy.Missing{*m}, nil
	}
	if t.cfg.Direct != nil && reply.says(lineNoApp) {
		return []deploy.Missing{{
			Item:  lang.Text("The app is not on the server yet"),
			Why:   lang.Text("Its first version comes from GitHub, with the services and the keys of the server"),
			Steps: []lang.Text{lang.Text("Choose the GitHub + Tailscale mode and install the first version with it")},
			Fix:   deploy.FixManual,
		}}, nil
	}
	if reply.refused() || reply.says(lineNoProgram) || reply.says(lineNoRule) || reply.says(lineNoKey) {
		missing := []deploy.Missing{t.checkPreparation(host, reply.lineWith(saysTailnetDeny))}
		if t.cfg.Direct != nil || !reply.refused() && !reply.says(lineNoApp) {
			return missing, nil
		}
		more, err := t.checkFirstInstall(p)
		return append(missing, more...), err
	}
	if !reply.says(lineNoApp) {
		return nil, nil // the server keeps its own keys
	}
	return t.checkFirstInstall(p)
}

// checkFirstInstall reports what this machine lacks to hand a new server its keys.
func (t *Target) checkFirstInstall(p deploy.Plan) ([]deploy.Missing, error) {
	var missing []deploy.Missing
	token, err := t.gitHubToken()
	if err != nil {
		return nil, err
	}
	if token != "" {
		if err := t.cfg.CheckGitHubToken(t.cfg.Repo, token); errors.Is(err, ErrGitHubToken) {
			token = ""
		} else if err != nil {
			return nil, err
		}
	}
	if token == "" && t.cfg.SaveGitHubToken != nil {
		missing = append(missing, deploy.Missing{
			Item: lang.Text("GitHub token for the server"),
			Why:  lang.Text("The server downloads each version of the app with it. Kept in your keyring; the server gets a copy."),
			Steps: []lang.Text{
				lang.Text("Open this page:"), lang.Text(urlNewGitHubToken + p.Name + "-server"),
				lang.Text("Create the token (classic: GitHub's image registry accepts no other kind) and paste it here"),
			},
			Fix:    deploy.FixInput,
			Secret: true,
			Accept: t.acceptGitHubToken,
		})
	}
	if t.cfg.DNSTokenMaker != nil {
		more, err := t.cfg.DNSTokenMaker.Check(p, dnsTokenSecret)
		if err != nil {
			return nil, err
		}
		missing = append(missing, more...)
	}
	return missing, nil
}

// dnsTokenSecret is what Target asks DNSTokenMaker for: a token for the server's certificate.
var dnsTokenSecret = deploy.Secret{Key: InputDNSToken, What: lang.Text("Proves to the certificate authority that the domain is yours"), Source: deploy.Created}

func (t *Target) gitHubToken() (string, error) {
	if t.cfg.GitHubToken == nil {
		return "", nil
	}
	return t.cfg.GitHubToken()
}

func (t *Target) acceptGitHubToken(value string) error {
	value = strings.TrimSpace(value)
	if err := t.cfg.CheckGitHubToken(t.cfg.Repo, value); err != nil {
		return err
	}
	return t.cfg.SaveGitHubToken(value)
}

// InstallVersion runs InstallCommand on the server over SSH with `sudo -n` (the D39 sudoers line allows that one
// command line) and returns nil only when the server says it runs version. The server keeps its keys: this machine
// sends one, through the command's standard input, only when the server says it has none or GitHub no longer takes it.
func (t *Target) InstallVersion(p deploy.Plan, version string) error {
	host := t.sshDestination()
	if host == "" {
		return ErrNoServerSSH
	}
	if !validRepo(t.cfg.Repo) {
		return ErrNoRepo
	}
	if t.cfg.Direct != nil {
		return t.sendVersion(host, version)
	}
	keys := InstallInput{LANAddress: t.cfg.LANAddress}
	for {
		said, err := t.runInstall(host, keys, version)
		switch {
		case said.needsPassword:
			return ErrNoInstallRule
		case err == nil && said.version:
			return nil
		case err != nil && said.noGitHubToken && keys.GitHubToken == "":
			token, tokenErr := t.gitHubToken()
			if tokenErr != nil {
				return tokenErr
			}
			if token == "" {
				return fmt.Errorf("%w: type it in DEPLOY", ErrNoGitHubToken)
			}
			keys.GitHubToken = token
		case err != nil && said.noDNSToken && keys.DNSToken == "":
			if t.cfg.DNSTokenMaker == nil {
				return ErrNoDNSToken
			}
			token, makeErr := t.cfg.DNSTokenMaker.Make(p, dnsTokenSecret)
			if makeErr != nil {
				return makeErr
			}
			keys.DNSToken = token
		case err != nil:
			return fmt.Errorf("%w %s: %s (%v)", ErrNotInstalled, version, said.last, err)
		default:
			return fmt.Errorf("%w %s: it runs %s", ErrNotInstalled, version, said.last)
		}
	}
}

var _ deploy.VersionReporter = (*Target)(nil)

// RunningVersion asks the server which version it runs. A server that is off, waits for an approval or has an older
// selfupdate does not say it: ErrNoRunningVersion.
func (t *Target) RunningVersion(p deploy.Plan) (string, error) {
	host := t.sshDestination()
	if host == "" {
		return "", ErrNoServerSSH
	}
	if !validRepo(t.cfg.Repo) {
		return "", ErrNoRepo
	}
	reply := t.askSending(host, sudoInEnglish+" sudo -n "+ReceiveCommand(t.cfg.Repo), []byte(askVersion))
	version := reply.last()
	if reply.err != nil || reply.approveURL != "" || !update.IsOutdated("v0.0.0", version) {
		return "", fmt.Errorf("%w: %s", ErrNoRunningVersion, version)
	}
	return version, nil
}

// sendVersion hands the server the version this computer built.
func (t *Target) sendVersion(host, version string) error {
	data, err := t.cfg.Direct.Package(version)
	if err != nil {
		return err
	}
	said, err := t.runOnServer(host, CommandReceive, data, version)
	switch {
	case said.needsPassword:
		return ErrNoInstallRule
	case err != nil:
		return fmt.Errorf("%w %s: %s (%v)", ErrNotInstalled, version, said.last, err)
	case !said.version:
		return fmt.Errorf("%w %s: it runs %s", ErrNotInstalled, version, said.last)
	}
	return nil
}

// serverSaid is what InstallVersion understood of the lines one install printed.
type serverSaid struct {
	needsPassword bool
	noGitHubToken bool
	noDNSToken    bool
	version       bool // the wanted version, alone in a line: the server runs it
	last          string
}

func (t *Target) runInstall(host string, keys InstallInput, version string) (serverSaid, error) {
	input, err := keys.Encode()
	if err != nil {
		return serverSaid{}, err
	}
	return t.runOnServer(host, CommandInstall, input, version)
}

// runOnServer runs one of RootCommands and reads whether the server ends up with version.
func (t *Target) runOnServer(host, subcommand string, input []byte, version string) (serverSaid, error) {
	t.cfg.Log("ssh " + host + " sudo -n " + BinPath + " " + subcommand + " " + t.cfg.Repo)
	var said serverSaid
	err := t.cfg.RunSSH(host, []string{sudoInEnglish, "sudo", "-n", BinPath, subcommand, t.cfg.Repo}, input, func(line string) {
		t.cfg.Log(line)
		line = strings.TrimSpace(line)
		if line == "" {
			return
		}
		said.last = line
		said.needsPassword = said.needsPassword || strings.Contains(line, sudoNeedsPassword)
		said.noGitHubToken = said.noGitHubToken || strings.Contains(line, ErrNoGitHubToken.Error()) ||
			strings.Contains(line, ErrGitHubStatus.Error()+" 401")
		said.noDNSToken = said.noDNSToken || strings.Contains(line, ErrNoDNSToken.Error())
		said.version = said.version || line == version
	})
	return said, err
}
