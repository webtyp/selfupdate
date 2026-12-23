package tests

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"webtyp.com/selfupdate"
)

func fakeRunErr(cmd selfupdate.Command) error {
	return errors.New("run failed")
}

func TestCompose_Backup(t *testing.T) {
	dir := t.TempDir()
	var runDir, runCmd string
	run := func(cmd selfupdate.Command) error {
		runDir = cmd.Dir
		runCmd = cmd.Name + " " + strings.Join(cmd.Args, " ")
		if cmd.Stdout != nil {
			cmd.Stdout.Write([]byte("dump"))
		}
		return nil
	}
	c := selfupdate.Compose{Dir: dir, Run: run, Probe: func() bool { return true }}

	var out strings.Builder
	err := c.Backup(&out)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if runDir != dir {
		t.Errorf("expected dir %s, got %s", dir, runDir)
	}
	expectedCmd := `docker compose exec -T db sh -c pg_dump -U "$POSTGRES_USER" "$POSTGRES_DB"`
	if runCmd != expectedCmd {
		t.Errorf("expected cmd %q, got %q", expectedCmd, runCmd)
	}
	if out.String() != "dump" {
		t.Errorf("expected output 'dump', got %q", out.String())
	}
}

func TestCompose_Pull(t *testing.T) {
	dir := t.TempDir()
	var runCmd string
	var runEnv []string
	run := func(cmd selfupdate.Command) error {
		runCmd = cmd.Name + " " + strings.Join(cmd.Args, " ")
		runEnv = cmd.Env
		return nil
	}
	c := selfupdate.Compose{Dir: dir, Run: run}

	err := c.Pull("ghcr.io/acme/shop:v1.2.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expectedCmd := "docker pull ghcr.io/acme/shop:v1.2.0"
	if runCmd != expectedCmd {
		t.Errorf("expected cmd %q, got %q", expectedCmd, runCmd)
	}
	wantDockerCfg := "DOCKER_CONFIG=" + filepath.Join(dir, "docker")
	if !sliceContains(runEnv, wantDockerCfg) {
		t.Errorf("expected env to contain %q, got %q", wantDockerCfg, runEnv)
	}
}

func sliceContains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

func TestCompose_Switch(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, selfupdate.FileEnv)
	initialEnv := "APP_DOMAIN=app.example.com\nAPP_IMAGE=old\n"
	os.WriteFile(envPath, []byte(initialEnv), 0600)

	var runCmd string
	run := func(cmd selfupdate.Command) error {
		runCmd = cmd.Name + " " + strings.Join(cmd.Args, " ")
		return nil
	}
	c := selfupdate.Compose{Dir: dir, Run: run}

	err := c.Switch("new")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedCmd := "docker compose up -d --no-deps app"
	if runCmd != expectedCmd {
		t.Errorf("expected cmd %q, got %q", expectedCmd, runCmd)
	}

	envContent, _ := os.ReadFile(envPath)
	expectedEnv := "APP_DOMAIN=app.example.com\nAPP_IMAGE=new\n"
	if string(envContent) != expectedEnv {
		t.Errorf("expected env %q, got %q", expectedEnv, envContent)
	}

	info, _ := os.Stat(envPath)
	if info.Mode().Perm() != 0600 {
		t.Errorf("expected mode 0600, got %v", info.Mode().Perm())
	}
}

func TestCompose_SwitchAddsMissingKey(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, selfupdate.FileEnv)
	initialEnv := "APP_DOMAIN=app.example.com\n"
	os.WriteFile(envPath, []byte(initialEnv), 0600)

	c := selfupdate.Compose{Dir: dir, Run: func(cmd selfupdate.Command) error { return nil }}

	err := c.Switch("new")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	envContent, _ := os.ReadFile(envPath)
	expectedEnv := "APP_DOMAIN=app.example.com\nAPP_IMAGE=new\n"
	if string(envContent) != expectedEnv {
		t.Errorf("expected env %q, got %q", expectedEnv, envContent)
	}
}

func TestCompose_Migrate(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, selfupdate.FileEnv)
	initialEnv := "APP_DOMAIN=app.example.com\nAPP_IMAGE=old\n"
	os.WriteFile(envPath, []byte(initialEnv), 0600)

	var runCmd string
	var runDir string
	var runEnv []string
	run := func(cmd selfupdate.Command) error {
		runCmd = cmd.Name + " " + strings.Join(cmd.Args, " ")
		runDir = cmd.Dir
		runEnv = cmd.Env
		return nil
	}
	c := selfupdate.Compose{Dir: dir, Run: run}

	err := c.Migrate("new")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedCmd := "docker compose run --rm --no-deps migrate"
	if runCmd != expectedCmd {
		t.Errorf("expected cmd %q, got %q", expectedCmd, runCmd)
	}
	if runDir != dir {
		t.Errorf("expected dir %q, got %q", dir, runDir)
	}
	wantDockerCfg := "DOCKER_CONFIG=" + filepath.Join(dir, selfupdate.DirDocker)
	if !sliceContains(runEnv, wantDockerCfg) || !sliceContains(runEnv, "APP_IMAGE=new") {
		t.Errorf("expected env to contain %q and APP_IMAGE=new, got %q", wantDockerCfg, runEnv)
	}

	envContent, _ := os.ReadFile(envPath)
	if string(envContent) != initialEnv {
		t.Errorf("expected .env to remain unchanged %q, got %q", initialEnv, envContent)
	}
}

func TestCompose_RunFails(t *testing.T) {
	dir := t.TempDir()
	c := selfupdate.Compose{Dir: dir, Run: fakeRunErr}
	err := c.Pull("ref")
	if err == nil || err.Error() != "run failed" {
		t.Errorf("expected 'run failed' error, got %v", err)
	}
}

func TestCompose_HealthURL(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, selfupdate.FileEnv)

	got, err := (selfupdate.Compose{Dir: dir}).HealthURL()
	if err != nil || got != "https://app:8443/health" {
		t.Fatalf("inside compose HealthURL() = %q, %v", got, err)
	}

	os.WriteFile(envPath, []byte("APP_DOMAIN=app.example.com\nLAN_ADDRESS=192.168.1.50\n"), 0o600)
	got, err = (selfupdate.Compose{Dir: dir, FromHost: true}).HealthURL()
	if err != nil || got != "https://192.168.1.50:443/health" {
		t.Fatalf("host LAN HealthURL() = %q, %v", got, err)
	}

	os.WriteFile(envPath, []byte("APP_DOMAIN=app.example.com\nLAN_ADDRESS=0.0.0.0\n"), 0o600)
	got, err = (selfupdate.Compose{Dir: dir, FromHost: true}).HealthURL()
	if err != nil || got != "https://127.0.0.1:443/health" {
		t.Fatalf("host 0.0.0.0 HealthURL() = %q, %v", got, err)
	}

	os.WriteFile(envPath, []byte("APP_DOMAIN=app.example.com\n"), 0o600)
	got, err = (selfupdate.Compose{Dir: dir, FromHost: true}).HealthURL()
	if err != nil || got != "https://127.0.0.1:443/health" {
		t.Fatalf("host default HealthURL() = %q, %v", got, err)
	}
}

func TestCompose_ServiceHealthy(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		out  string
		want bool
	}{
		{"ndjson healthy", "{\"Service\":\"db\",\"Health\":\"healthy\"}\n", true},
		{"ndjson starting", "{\"Service\":\"db\",\"Health\":\"starting\"}\n", false},
		{"array healthy", `[{"Service":"db","Health":"healthy"}]`, true},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotCmd string
			c := selfupdate.Compose{
				Dir: dir,
				Run: func(cmd selfupdate.Command) error {
					gotCmd = cmd.Name + " " + strings.Join(cmd.Args, " ")
					if cmd.Stdout != nil {
						cmd.Stdout.Write([]byte(tc.out))
					}
					return nil
				},
			}
			if got := c.ServiceHealthy(selfupdate.ServiceDB); got != tc.want {
				t.Errorf("ServiceHealthy() = %v, want %v", got, tc.want)
			}
			if gotCmd != "docker compose ps --format json db" {
				t.Errorf("cmd = %q", gotCmd)
			}
		})
	}
}

func TestCompose_Logs(t *testing.T) {
	dir := t.TempDir()
	var gotCmd string
	c := selfupdate.Compose{
		Dir: dir,
		Run: func(cmd selfupdate.Command) error {
			gotCmd = cmd.Name + " " + strings.Join(cmd.Args, " ")
			if cmd.Stdout != nil {
				cmd.Stdout.Write([]byte("line1\nline2\n"))
			}
			return nil
		},
	}
	got := c.Logs(selfupdate.ServiceApp, 30)
	if gotCmd != "docker compose logs --tail 30 app" {
		t.Errorf("cmd = %q", gotCmd)
	}
	if got != "line1\nline2" {
		t.Errorf("Logs() = %q", got)
	}
}
