package selfupdate

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"webtyp.com/deploy"
	"webtyp.com/lang"
)

// Server is the deploy target of a self-hosted app: a server you own running
// Docker Compose, kept up to date by this supervisor.
// Example (config/deploy.go): return deploy.Plan{Name: "shop", Domain: "app.example.com", Target: selfupdate.Server}
const Server deploy.TargetID = "webtyp.com/selfupdate.Server"

var (
	ErrNoRootDir = errors.New("selfupdate: RootDir is required")
	ErrNoServer  = errors.New("selfupdate: web/server/main.go is missing")
	// ErrNoServerSSH: there is no SERVER_SSH to reach the server.
	ErrNoServerSSH = errors.New("selfupdate: SERVER_SSH is not set in the project's .env")
	// ErrNoRepo: the project has no github.com origin, so there is no <owner/repo> to install.
	ErrNoRepo = errors.New("selfupdate: the project's owner/repo is unknown (no github.com origin)")
	// ErrNoInstallRule: sudo asked for a password, so the server is not prepared yet: DEPLOY does it (D47).
	ErrNoInstallRule = errors.New("selfupdate: the server is not prepared to install without a password yet: DEPLOY does it")
	// ErrServerSSHValue: SERVER_SSH must be user@server; the user is not root, because all it may do is install the app.
	ErrServerSSHValue = errors.New("selfupdate: SERVER_SSH must be user@server such as deploy@203.0.113.7, and the user not root")
	// ErrNotInstalled: the server did not end up running the version; the text is the last thing it said.
	ErrNotInstalled = errors.New("selfupdate: the server did not install the version")
)

// EnvServerSSH is the project's .env key with the SSH destination of the server, user@server (server may be a
// ~/.ssh/config alias). Configuration, not a secret (skill secrets): each developer reaches it with their own SSH key.
const EnvServerSSH = "SERVER_SSH"

// sudoNeedsPassword is what `sudo -n` prints when no rule lets the command run without a password.
const sudoNeedsPassword = "a password is required"

// What serverCheck prints when the server lacks something; nothing = ready to install.
const (
	lineNoProgram = "selfupdate-check: no program"
	lineNoRule    = "selfupdate-check: no sudo rule"
	lineNoApp     = "selfupdate-check: app not installed"
	lineNoKey     = "selfupdate-check: this computer may not send versions"
	lineHasUser   = "selfupdate-check: user exists"
)

// TargetConfig configures Target.
type TargetConfig struct {
	RootDir string
	Store   deploy.Destination // runtime secrets store

	// Repo is the app's <owner/repo> (the install argument); "" = unknown, InstallVersion answers ErrNoRepo.
	Repo string
	// ServerSSH is EnvServerSSH as read from the project's .env; SaveServerSSH writes it there when a person types it.
	ServerSSH     string
	SaveServerSSH func(value string) error
	// ServerAdmin is EnvServerAdmin as read from the project's .env; SaveServerAdmin writes it there when a person types it.
	ServerAdmin     string
	SaveServerAdmin func(value string) error
	// LANAddress is EnvLANAddress as read from the project's .env: the server's address the app is published on;
	// "" keeps the one the server has.
	LANAddress string

	// Direct makes this computer build each version and send it to the server, which must already run the app;
	// nil = the server downloads what GitHub built.
	Direct *Direct

	// GitHubToken reads the token a new server needs to download the app, from the person's keyring ("" = none yet);
	// SaveGitHubToken keeps the one they type. CheckGitHubToken refuses one that cannot do it; nil = ask GitHub.
	GitHubToken      func() (string, error)
	SaveGitHubToken  func(value string) error
	CheckGitHubToken func(repo, token string) error
	// DNSTokenMaker makes the Cloudflare token a new server proves its domain with (goflare.NewDNSTokenMaker).
	DNSTokenMaker deploy.SecretMaker

	// Log receives each line the server prints while installing (DEPLOY's TUI and MCP); nil = discarded.
	Log func(...any)
	// RunSSH runs args on host with input as the command's standard input and hands each output line to line; nil =
	// `ssh -o BatchMode=yes host args…`, which never waits for a keyboard.
	RunSSH func(host string, args []string, input []byte, line func(string)) error
}

// Direct is how a computer that builds the versions itself hands them over (Receive).
type Direct struct {
	// Publisher is its public key (EncodePublisher). DEPLOY adds it to the server with the administrator's password.
	Publisher string
	// Package is version built and signed (SentVersion.Pack).
	Package func(version string) ([]byte, error)
}

// Target implements deploy.Target and deploy.Installer for a self-hosted server running Docker Compose.
type Target struct {
	cfg TargetConfig

	mu        sync.Mutex
	serverSSH string
	admin     string
}

var _ deploy.Installer = (*Target)(nil)
var _ deploy.Target = (*Target)(nil)

// NewTarget returns a Target for a self-hosted application.
// Example: target, err := selfupdate.NewTarget(selfupdate.TargetConfig{RootDir: "."})
func NewTarget(cfg TargetConfig) (*Target, error) {
	if cfg.RootDir == "" {
		return nil, ErrNoRootDir
	}
	if cfg.Direct != nil && (!validPublisher(cfg.Direct.Publisher) || cfg.Direct.Package == nil) {
		return nil, ErrPublisher
	}
	if cfg.Log == nil {
		cfg.Log = func(...any) {}
	}
	if cfg.RunSSH == nil {
		cfg.RunSSH = defaultRunSSH
	}
	if cfg.CheckGitHubToken == nil {
		cfg.CheckGitHubToken = func(repo, token string) error { return GitHub{Repo: repo, Token: token}.CheckServerToken() }
	}
	t := &Target{cfg: cfg}
	// A value that cannot be used is asked for again by Check, with its format.
	if v := strings.TrimSpace(cfg.ServerSSH); validSSHDestination(v) {
		t.serverSSH = v
	}
	if v := strings.TrimSpace(cfg.ServerAdmin); validUser(v) {
		t.admin = v
	}
	return t, nil
}

func (t *Target) ID() deploy.TargetID { return Server }

func (t *Target) Check(p deploy.Plan, ci deploy.Destination) ([]deploy.Missing, error) {
	if !validName(p.Name) {
		return nil, ErrAppName
	}
	if !validDomain(p.Domain) {
		return nil, ErrAppDomain
	}

	serverPath := filepath.Join(t.cfg.RootDir, "web", "server", "main.go")
	if _, err := os.Stat(serverPath); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrNoServer, serverPath)
	}

	var missing []deploy.Missing

	serverMissing, err := t.checkServer(p)
	if err != nil {
		return nil, err
	}
	missing = append(missing, serverMissing...)

	if t.cfg.Store != nil {
		for _, s := range p.Secrets {
			isRuntime := false
			for _, pl := range s.To {
				if pl == deploy.ToRuntime {
					isRuntime = true
					break
				}
			}
			if !isRuntime {
				continue
			}
			has, err := t.cfg.Store.Has(s.Key)
			if err != nil {
				return nil, err
			}
			if !has {
				key := s.Key
				missing = append(missing, deploy.Missing{
					Item:   s.What,
					Why:    lang.Text("Required by the server environment"),
					Steps:  s.Guide,
					Fix:    deploy.FixInput,
					Secret: true,
					Accept: func(val string) error { return t.cfg.Store.Put(key, val) },
				})
			}
		}
	}

	return missing, nil
}

// Provision does nothing: the server gets the app with the first version (InstallVersion).
func (t *Target) Provision(p deploy.Plan, ci deploy.Destination) error { return nil }

func (t *Target) sshDestination() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.serverSSH
}

func (t *Target) acceptServerSSH(value string) error {
	value = strings.TrimSpace(value)
	if !validSSHDestination(value) {
		return ErrServerSSHValue
	}
	if t.cfg.SaveServerSSH != nil {
		if err := t.cfg.SaveServerSSH(value); err != nil {
			return err
		}
	}
	t.mu.Lock()
	t.serverSSH = value
	t.mu.Unlock()
	return nil
}

// validSSHDestination accepts user@server and nothing ssh or the server's shell could read as something else.
func validSSHDestination(s string) bool {
	user, host, ok := strings.Cut(s, "@")
	return ok && validUser(user) && host != "" && !strings.HasPrefix(host, "-") && !strings.ContainsAny(host, " \t\n\r;|&$`'\"@")
}

func defaultRunSSH(host string, args []string, input []byte, line func(string)) error {
	// The timeouts turn a server that is off, or a connection lost halfway, into an error instead of a long silence.
	cmd := exec.Command("ssh", append([]string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=15",
		"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=4", "--", host}, args...)...)
	cmd.Stdin = bytes.NewReader(input) // ends at once: a prompt on the server fails instead of waiting
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			line(sc.Text())
		}
		io.Copy(io.Discard, pr) // a line too long to scan must not block ssh
		close(done)
	}()
	err := cmd.Wait()
	pw.Close()
	<-done
	return err
}

func (t *Target) Rotate(p deploy.Plan, ci deploy.Destination) error { return nil }

func (t *Target) Runtime(p deploy.Plan) deploy.Destination { return t.cfg.Store }

func (t *Target) Job(p deploy.Plan) deploy.Job { return deploy.Job{} }
