package selfupdate

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	cmdDocker     = "docker"
	argCompose    = "compose"
	argExec       = "exec"
	argNoTTY      = "-T"
	argPull       = "pull"
	argUp         = "up"
	argDetach     = "-d"
	argNoDeps     = "--no-deps"
	argPS         = "ps"
	argFormat     = "--format"
	argJSON       = "json"
	argLogs       = "logs"
	argTail       = "--tail"
	argShell      = "sh"
	argShellC     = "-c"
	// dumpScript runs inside the db container, with the user and database the
	// official image already knows from its environment.
	dumpScript = `pg_dump -U "$POSTGRES_USER" "$POSTGRES_DB"`
	// recreateEmptyDatabaseScript runs inside the db container as the owner (POSTGRES_USER): drops the app's database and creates it empty.
	recreateEmptyDatabaseScript = `psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d postgres -c "DROP DATABASE IF EXISTS \"$POSTGRES_DB\" WITH (FORCE)" -c "CREATE DATABASE \"$POSTGRES_DB\""`
	// loadSQLScript runs the SQL read from stdin into the app's database as the owner; it stops at the first error.
	loadSQLScript      = `psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"`
	argStop            = "stop"
	envSeparator       = "="
	lineEnd            = "\n"
	healthScheme       = "https://"
	healthPath         = "/health"
	hostHTTPSPort      = "443"
	wildcardIPv4       = "0.0.0.0"
	healthStateHealthy = "healthy"
	healthTimeout      = 5 * time.Second
)


// Command is one docker invocation the supervisor makes.
type Command struct {
	Dir    string
	Env    []string  // extra KEY=VALUE pairs on top of the process environment
	Stdin  io.Reader // nil = none
	Stdout io.Writer // nil = discarded
	Name   string
	Args   []string
}

// Compose is the Engine over the docker CLI, run in the app's folder.
// Example: selfupdate.Compose{Dir: selfupdate.AppDir("shop")}
type Compose struct {
	Dir      string
	FromHost bool                  // true on the host (install): probes https://<LAN_ADDRESS>:443/health
	Run      func(c Command) error // nil = os/exec
	Probe    func() bool           // nil = HTTPS GET of the app's /health
}

var _ Engine = Compose{}

func (c Compose) Backup(w io.Writer) error {
	return c.run(w, nil, cmdDocker, argCompose, argExec, argNoTTY, ServiceDB, argShell, argShellC, dumpScript)
}

func (c Compose) Pull(ref string) error { return c.run(io.Discard, nil, cmdDocker, argPull, ref) }

func (c Compose) Load(r io.Reader) error {
	return c.runWithStdin(r, io.Discard, nil, cmdDocker, argLoad)
}

const argLoad = "load"
const argRun = "run"
const argRemove = "--rm"

// Migrate runs the migration program of image ref (the compose service "migrate", owner user)
// without touching .env: APP_IMAGE in the process environment wins over .env for this one command.
func (c Compose) Migrate(ref string) error {
	return c.run(io.Discard, []string{EnvAppImage + envSeparator + ref}, cmdDocker, argCompose, argRun, argRemove, argNoDeps, ServiceMigrate)
}

func (c Compose) Switch(ref string) error {
	if err := setEnv(filepath.Join(c.Dir, FileEnv), EnvAppImage, ref); err != nil {
		return err
	}
	return c.run(io.Discard, nil, cmdDocker, argCompose, argUp, argDetach, argNoDeps, ServiceApp)
}

// StopService stops a single compose service without touching its dependencies.
func (c Compose) StopService(service string) error {
	return c.run(io.Discard, nil, cmdDocker, argCompose, argStop, service)
}

// RecreateEmptyDatabase drops the app database and creates it empty inside the db container.
func (c Compose) RecreateEmptyDatabase() error {
	return c.run(io.Discard, nil, cmdDocker, argCompose, argExec, argNoTTY, ServiceDB, argShell, argShellC, recreateEmptyDatabaseScript)
}

// LoadSQL streams r into psql inside the db container as the database owner.
func (c Compose) LoadSQL(r io.Reader) error {
	return c.runWithStdin(r, io.Discard, nil, cmdDocker, argCompose, argExec, argNoTTY, ServiceDB, argShell, argShellC, loadSQLScript)
}

// HealthURL returns the /health URL Healthy probes: https://app:8443/health inside the
// compose network, or https://<LAN_ADDRESS>:443/health when running on the host (FromHost).
// Example: u, err := (selfupdate.Compose{Dir: dir, FromHost: true}).HealthURL()
func (c Compose) HealthURL() (string, error) {
	if !c.FromHost {
		return healthScheme + ServiceApp + ":" + AppPort + healthPath, nil
	}
	addr, err := readEnv(filepath.Join(c.Dir, FileEnv), EnvLANAddress)
	if err != nil || addr == "" || addr == wildcardIPv4 {
		addr = DefaultLANAddress
	}
	return healthScheme + net.JoinHostPort(addr, hostHTTPSPort) + healthPath, nil
}

// Healthy asks the app's office door for /health and verifies its certificate
// against APP_DOMAIN (the name the certificate is for).
func (c Compose) Healthy() bool {
	if c.Probe != nil {
		return c.Probe()
	}
	domain, err := readEnv(filepath.Join(c.Dir, FileEnv), EnvAppDomain)
	if err != nil || domain == "" { // without the name the certificate cannot be checked
		return false
	}
	target, err := c.HealthURL()
	if err != nil {
		return false
	}
	client := &http.Client{
		Timeout:   healthTimeout,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{ServerName: domain}},
	}
	resp, err := client.Get(target)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

type composePSEntry struct {
	Service string `json:"Service"`
	Health  string `json:"Health"`
}

// ServiceHealthy reports whether docker compose reports service as healthy.
func (c Compose) ServiceHealthy(service string) bool {
	var out bytes.Buffer
	if err := c.run(&out, nil, cmdDocker, argCompose, argPS, argFormat, argJSON, service); err != nil {
		return false
	}
	raw := strings.TrimSpace(out.String())
	if raw == "" {
		return false
	}
	var entries []composePSEntry
	if strings.HasPrefix(raw, "[") {
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			return false
		}
	} else {
		for _, line := range strings.Split(raw, lineEnd) {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var e composePSEntry
			if err := json.Unmarshal([]byte(line), &e); err != nil {
				return false
			}
			entries = append(entries, e)
		}
	}
	for _, e := range entries {
		if (e.Service == "" || e.Service == service) && strings.EqualFold(e.Health, healthStateHealthy) {
			return true
		}
	}
	return false
}

// Logs returns the last tail lines of logs for service from docker compose.
func (c Compose) Logs(service string, tail int) string {
	var out bytes.Buffer
	if err := c.run(&out, nil, cmdDocker, argCompose, argLogs, argTail, strconv.Itoa(tail), service); err != nil {
		return ""
	}
	return strings.TrimSpace(out.String())
}

func (c Compose) run(stdout io.Writer, env []string, name string, args ...string) error {
	return c.runWithStdin(nil, stdout, env, name, args...)
}

func (c Compose) runWithStdin(stdin io.Reader, stdout io.Writer, env []string, name string, args ...string) error {
	var cmdEnv []string
	if c.Dir != "" {
		cmdEnv = append(cmdEnv, EnvDockerConfig+envSeparator+filepath.Join(c.Dir, DirDocker))
	}
	cmdEnv = append(cmdEnv, env...)
	cmdArgs := Command{Dir: c.Dir, Env: cmdEnv, Stdin: stdin, Stdout: stdout, Name: name, Args: args}
	if c.Run != nil {
		return c.Run(cmdArgs)
	}
	var stderr bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Dir = c.Dir
	if len(cmdEnv) > 0 {
		cmd.Env = append(os.Environ(), cmdEnv...)
	}
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// setEnv writes key=value in the .env file, keeping every other line; atomic, owner-only.
func setEnv(path, key, value string) error {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var out []string
	found := false
	for _, line := range strings.Split(string(data), lineEnd) {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, key+envSeparator) {
			out = append(out, key+envSeparator+value)
			found = true
			continue
		}
		out = append(out, line)
	}
	if !found {
		out = append(out, key+envSeparator+value)
	}
	return writeAtomic(path, []byte(strings.Join(out, lineEnd)+lineEnd))
}

func readEnv(path, key string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), lineEnd) {
		if v, ok := strings.CutPrefix(line, key+envSeparator); ok && v != "" {
			return v, nil
		}
	}
	return "", nil
}
