package selfupdate

import (
	"errors"
	"fmt"
	"strings"

	"webtyp.com/deploy"
	"webtyp.com/lang"
)

// serverCheck is the shell line Check runs on the server without root: it changes nothing and prints what is missing.
func serverCheck(app, repo string) string {
	return "test -x " + BinPath + " || echo '" + lineNoProgram + "'; " +
		"sudo -n -l " + InstallCommand(repo) + " >/dev/null 2>&1 || echo '" + lineNoRule + "'; " +
		"test -d " + AppDir(app) + " || echo '" + lineNoApp + "'"
}

// checkServer reports what only a person can give before a version can be installed, so nobody waits for the whole
// build to hear it at the end.
func (t *Target) checkServer(p deploy.Plan) ([]deploy.Missing, error) {
	host := t.sshDestination()
	if host == "" {
		return []deploy.Missing{{
			Item:   lang.Text("Server SSH address"),
			Why:    lang.Text("DEPLOY installs and updates the server over SSH, with your own SSH key. Saved as SERVER_SSH in the project's .env (not a secret)."),
			Steps:  []lang.Text{lang.Text("Type the SSH destination of the server, e.g. deploy@203.0.113.7 or an alias from ~/.ssh/config")},
			Fix:    deploy.FixInput,
			Accept: t.acceptServerSSH,
		}}, nil
	}
	if !validRepo(t.cfg.Repo) {
		return []deploy.Missing{{
			Item:  lang.Text("GitHub repository of the project"),
			Why:   lang.Text("The server downloads each version from it"),
			Steps: []lang.Text{lang.Text("Publish the project on GitHub: gonew add-remote <path> --owner <owner>")},
			Fix:   deploy.FixManual,
		}}, nil
	}

	said := map[string]bool{}
	last := ""
	if err := t.cfg.RunSSH(host, []string{serverCheck(p.Name, t.cfg.Repo)}, nil, func(line string) {
		line = strings.TrimSpace(line)
		said[line], last = true, line
	}); err != nil {
		return []deploy.Missing{{
			Item: lang.Text("Server not reachable over SSH"),
			Why:  lang.Text(fmt.Sprintf("%s does not accept the connection (%v: %s). GitHub still publishes the version.", host, err, last)),
			Steps: []lang.Text{
				lang.Text("Check that the server is on and that this command enters without a password: ssh " + host),
			},
			Fix: deploy.FixManual,
		}}, nil
	}
	if said[lineNoProgram] {
		return []deploy.Missing{{
			Item:  lang.Text("The selfupdate program on the server"),
			Why:   lang.Text("It installs and updates the app there"),
			Steps: []lang.Text{lang.Text("Follow Step 1 of https://github.com/webtyp/selfupdate#readme on the server")},
			Fix:   deploy.FixManual,
		}}, nil
	}
	if said[lineNoRule] {
		return []deploy.Missing{{
			Item:  lang.Text("Permission to install on the server without a password"),
			Why:   lang.Text("Only an administrator of the server can give it, once"),
			Steps: []lang.Text{lang.Text("Run in a terminal: " + t.firstTimeCommand(host) + " and press Enter at each question: DEPLOY sends the keys later")},
			Fix:   deploy.FixManual,
		}}, nil
	}
	if !said[lineNoApp] {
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
				lang.Text("Open https://github.com/settings/tokens/new?scopes=repo,read:packages&description=" + p.Name + "-server"),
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

// firstTimeCommand is what a person with the server's administrator password runs once: it leaves the sudoers line (D39).
func (t *Target) firstTimeCommand(host string) string {
	return "ssh -t " + host + " sudo " + InstallCommand(t.cfg.Repo)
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
	keys := InstallInput{LANAddress: t.cfg.LANAddress}
	for {
		said, err := t.runInstall(host, keys, version)
		switch {
		case said.needsPassword:
			return fmt.Errorf("%w: run once in a terminal: %s", ErrNoInstallRule, t.firstTimeCommand(host))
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
	t.cfg.Log("ssh " + host + " sudo -n " + InstallCommand(t.cfg.Repo))
	var said serverSaid
	err = t.cfg.RunSSH(host, []string{"sudo", "-n", BinPath, CommandInstall, t.cfg.Repo}, input, func(line string) {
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
