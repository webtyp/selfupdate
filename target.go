package selfupdate

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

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
	// ErrNoServerSSH: the server is not answering and there is no SERVER_SSH to reach it.
	ErrNoServerSSH = errors.New("selfupdate: SERVER_SSH is not set in the project's .env")
	// ErrNoRepo: the project has no github.com origin, so there is no <owner/repo> to install.
	ErrNoRepo = errors.New("selfupdate: the project's owner/repo is unknown (no github.com origin)")
	// ErrNoInstallRule: sudo asked for a password, so the D39 sudoers line is not on the server yet; the error carries
	// the one command that installs it.
	ErrNoInstallRule = errors.New("selfupdate: the server does not allow the install without a password yet")
	// ErrServerSSHValue: SERVER_SSH must be one SSH destination (user@host or a ~/.ssh/config alias), nothing else.
	ErrServerSSHValue = errors.New("selfupdate: SERVER_SSH must be one SSH destination such as deploy@203.0.113.7")
)

// EnvServerSSH is the project's .env key with the SSH destination of the server (user@host or a ~/.ssh/config
// alias). Configuration, not a secret (skill secrets): each developer reaches it with their own SSH key.
const EnvServerSSH = "SERVER_SSH"

// sudoNeedsPassword is what `sudo -n` prints when no rule lets the command run without a password.
const sudoNeedsPassword = "a password is required"

const (
	healthTimeoutSec  = 3
	defaultHealthPath = "/health"
)

// TargetConfig configures Target.
type TargetConfig struct {
	RootDir string
	Probe   func(url string) (int, error) // nil = HTTPS GET with TLS verification
	Store   deploy.Destination            // runtime secrets store

	// Repo is the app's <owner/repo> (the install argument); "" = unknown, Provision answers ErrNoRepo.
	Repo string
	// ServerSSH is EnvServerSSH as read from the project's .env; SaveServerSSH writes it there when a person types it.
	ServerSSH     string
	SaveServerSSH func(value string) error
	// Log receives each line the server prints while installing (DEPLOY's TUI and MCP); nil = discarded.
	Log func(...any)
	// RunSSH runs args on host and hands each output line to line; nil = `ssh -o BatchMode=yes host args…` with an
	// empty stdin, so nothing ever waits for a keyboard.
	RunSSH func(host string, args []string, line func(string)) error
}

// Target implements deploy.Target for a self-hosted server running Docker Compose.
type Target struct {
	rootDir string
	probe   func(url string) (int, error)
	store   deploy.Destination

	repo      string
	mu        sync.Mutex
	serverSSH string
	saveSSH   func(string) error
	log       func(...any)
	runSSH    func(host string, args []string, line func(string)) error
}

var _ deploy.Target = (*Target)(nil)

// NewTarget returns a Target for a self-hosted application.
// Example: target, err := selfupdate.NewTarget(selfupdate.TargetConfig{RootDir: "."})
func NewTarget(cfg TargetConfig) (*Target, error) {
	if cfg.RootDir == "" {
		return nil, ErrNoRootDir
	}
	probe := cfg.Probe
	if probe == nil {
		probe = defaultProbe
	}
	log := cfg.Log
	if log == nil {
		log = func(...any) {}
	}
	runSSH := cfg.RunSSH
	if runSSH == nil {
		runSSH = defaultRunSSH
	}
	return &Target{
		rootDir:   cfg.RootDir,
		probe:     probe,
		store:     cfg.Store,
		repo:      cfg.Repo,
		serverSSH: strings.TrimSpace(cfg.ServerSSH),
		saveSSH:   cfg.SaveServerSSH,
		log:       log,
		runSSH:    runSSH,
	}, nil
}

func (t *Target) ID() deploy.TargetID { return Server }

func (t *Target) Check(p deploy.Plan, ci deploy.Destination) ([]deploy.Missing, error) {
	if !validName(p.Name) {
		return nil, ErrAppName
	}
	if !validDomain(p.Domain) {
		return nil, ErrAppDomain
	}

	serverPath := filepath.Join(t.rootDir, "web", "server", "main.go")
	if _, err := os.Stat(serverPath); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrNoServer, serverPath)
	}

	var missing []deploy.Missing

	healthURL := "https://" + p.Domain + defaultHealthPath
	if !t.healthy(healthURL) {
		if t.sshDestination() == "" && t.saveSSH != nil {
			missing = append(missing, deploy.Missing{
				Item:   lang.Text("Server SSH address"),
				Why:    lang.Text("DEPLOY installs and updates the server over SSH, with your own SSH key. Saved as SERVER_SSH in the project's .env (not a secret)."),
				Steps:  []lang.Text{lang.Text("Type the SSH destination of the server, e.g. deploy@203.0.113.7 or an alias from ~/.ssh/config")},
				Fix:    deploy.FixInput,
				Accept: t.acceptServerSSH,
			})
		}
		missing = append(missing, deploy.Missing{
			Item: lang.Text("Server installation"),
			Why:  lang.Text("The application server is not responding at " + healthURL),
			Fix:  deploy.FixAutomatic,
		})
	}

	if t.store != nil {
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
			has, err := t.store.Has(s.Key)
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
					Accept: func(val string) error { return t.store.Put(key, val) },
				})
			}
		}
	}

	return missing, nil
}

// Provision installs or updates the app on the server when it is not answering: it runs InstallCommand over SSH with
// `sudo -n` (the D39 sudoers line allows that one command line) and hands every line to Log. Without that line sudo
// asks for a password: ErrNoInstallRule carries the single command a person runs once to leave it there.
func (t *Target) Provision(p deploy.Plan, ci deploy.Destination) error {
	if t.healthy("https://" + p.Domain + defaultHealthPath) {
		return nil
	}
	host := t.sshDestination()
	if host == "" {
		return ErrNoServerSSH
	}
	if !validRepo(t.repo) {
		return ErrNoRepo
	}
	t.log("ssh " + host + " sudo -n " + InstallCommand(t.repo))
	needsPassword := false
	err := t.runSSH(host, []string{"sudo", "-n", BinPath, CommandInstall, t.repo}, func(line string) {
		if strings.Contains(line, sudoNeedsPassword) {
			needsPassword = true
		}
		t.log(line)
	})
	if needsPassword {
		return fmt.Errorf("%w: run once in a terminal: ssh -t %s sudo %s", ErrNoInstallRule, host, InstallCommand(t.repo))
	}
	return err
}

func (t *Target) healthy(url string) bool {
	code, _ := t.probe(url)
	return code == http.StatusOK
}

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
	if err := t.saveSSH(value); err != nil {
		return err
	}
	t.mu.Lock()
	t.serverSSH = value
	t.mu.Unlock()
	return nil
}

// validSSHDestination accepts one token without spaces or a leading dash (ssh would read it as an option).
func validSSHDestination(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") && !strings.ContainsAny(s, " \t\n\r;|&$`'\"")
}

func defaultRunSSH(host string, args []string, line func(string)) error {
	cmd := exec.Command("ssh", append([]string{"-o", "BatchMode=yes", "--", host}, args...)...)
	cmd.Stdin = nil // /dev/null: a prompt on the server fails instead of waiting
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
		close(done)
	}()
	err := cmd.Wait()
	pw.Close()
	<-done
	return err
}

func (t *Target) Rotate(p deploy.Plan, ci deploy.Destination) error { return nil }

func (t *Target) Runtime(p deploy.Plan) deploy.Destination { return t.store }

func (t *Target) Job(p deploy.Plan) deploy.Job { return deploy.Job{} }

func defaultProbe(url string) (int, error) {
	client := &http.Client{
		Timeout: healthTimeoutSec * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: false},
		},
	}
	resp, err := client.Get(url)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}
