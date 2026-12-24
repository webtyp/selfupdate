package tests

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"webtyp.com/crypto/asym"
	"webtyp.com/selfupdate"
	"webtyp.com/update"
)

func buildInstallRelease(t *testing.T, pub, priv []byte) fakeReleases {
	t.Helper()
	compose, err := selfupdate.ComposeFile(selfupdate.App{
		Name:   "acme-shop",
		Domain: "app.example.com",
		Repo:   "acme/shop",
	})
	if err != nil {
		t.Fatal(err)
	}
	m := update.Manifest{
		Version:       "v1.0.0",
		Image:         testImage,
		Digest:        testDigest,
		ComposeDigest: update.Digest(compose),
	}
	text, sig, err := update.SignManifest(m, priv)
	if err != nil {
		t.Fatal(err)
	}
	return fakeReleases{
		tag: "v1.0.0",
		assets: map[string][]byte{
			update.ManifestAsset:  text,
			update.SignatureAsset: sig,
			update.ComposeAsset:   compose,
		},
	}
}

func TestDecodePublicKey_RawAndBase64(t *testing.T) {
	pub, _, err := asym.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	gotRaw, err := selfupdate.DecodePublicKey(pub)
	if err != nil || string(gotRaw) != string(pub) {
		t.Fatalf("DecodePublicKey(raw) err = %v", err)
	}
	b64 := base64.StdEncoding.EncodeToString(pub) + "\n"
	gotB64, err := selfupdate.DecodePublicKey([]byte(b64))
	if err != nil || string(gotB64) != string(pub) {
		t.Fatalf("DecodePublicKey(b64) err = %v", err)
	}
	if _, err := selfupdate.DecodePublicKey([]byte("not-a-key")); !errors.Is(err, selfupdate.ErrPublicKey) {
		t.Fatalf("expected ErrPublicKey, got %v", err)
	}
}

func TestInstall_ValidationErrors(t *testing.T) {
	pub, _, _ := asym.GenerateKeyPair()
	b64 := base64.StdEncoding.EncodeToString(pub)

	cases := []struct {
		cfg  selfupdate.InstallConfig
		want error
	}{
		{selfupdate.InstallConfig{Repo: "bad"}, selfupdate.ErrAppRepo},
		{selfupdate.InstallConfig{Repo: "acme/shop", PublicKey: "bad"}, selfupdate.ErrPublicKey},
		{selfupdate.InstallConfig{Repo: "acme/shop", PublicKey: b64}, selfupdate.ErrNoGitHubToken},
		{selfupdate.InstallConfig{Repo: "acme/shop", PublicKey: b64, GitHubToken: "gh"}, selfupdate.ErrNoTunnelToken},
		{selfupdate.InstallConfig{Repo: "acme/shop", PublicKey: b64, GitHubToken: "gh", TunnelToken: "tun"}, selfupdate.ErrNoDNSToken},
	}
	for _, tc := range cases {
		_, err := selfupdate.Install(tc.cfg)
		if !errors.Is(err, tc.want) {
			t.Errorf("Install(%+v) = %v, want %v", tc.cfg, err, tc.want)
		}
	}
}

func TestInstall_ProvisionsAndStarts(t *testing.T) {
	pub, priv, err := asym.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	rel := buildInstallRelease(t, pub, priv)
	root := t.TempDir()
	eng := &fakeEngine{healthy: true}
	var upCalls [][]string
	uidByFile := make(map[string]int)

	cfg := selfupdate.InstallConfig{
		Repo:               "acme/shop",
		Root:               root,
		PublicKey:          base64.StdEncoding.EncodeToString(pub),
		GitHubToken:        "gh-secret",
		TunnelToken:        "tun-secret",
		DNSToken:           "dns-secret",
		Releases:           rel,
		SupervisorReleases: supervisorRelease(supervisorRef, "signed"),
		VerifyRelease:      signedBy,
		Engine:             func(string) selfupdate.Engine { return eng },
		Up: func(_ string, services ...string) error {
			upCalls = append(upCalls, services)
			return nil
		},
		Chown: func(path string, uid, _ int) error {
			name := strings.TrimSuffix(filepath.Base(path), ".tmp")
			uidByFile[name] = uid
			return nil
		},
		Wait:  10 * time.Second,
		Every: time.Second,
		Sleep: func(time.Duration) {},
	}

	st, err := selfupdate.Install(cfg)
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	if st.Version != "v1.0.0" {
		t.Fatalf("Version = %q, want v1.0.0", st.Version)
	}
	if len(upCalls) != 2 || len(upCalls[0]) != 1 || upCalls[0][0] != selfupdate.ServiceDB || len(upCalls[1]) != 0 {
		t.Fatalf("unexpected Up calls: %+v", upCalls)
	}

	appDir := filepath.Join(root, "acme-shop")
	secretsDir := filepath.Join(appDir, selfupdate.DirSecrets)
	wantUID := map[string]int{
		selfupdate.SecretDBOwner:          0,
		selfupdate.SecretDBApp:            0,
		selfupdate.FileInitDB:             selfupdate.PostgresUID,
		selfupdate.SecretDatabaseURL:      selfupdate.NonRootUID,
		selfupdate.SecretDatabaseOwnerURL: selfupdate.NonRootUID,
		selfupdate.SecretDNSToken:         selfupdate.NonRootUID,
		selfupdate.SecretSupervisorToken:  selfupdate.NonRootUID,
		selfupdate.SecretRestoreToken:     0,
		selfupdate.SecretTunnelToken:      selfupdate.NonRootUID,
		selfupdate.SecretGitHubToken:      0,
	}
	for name, want := range wantUID {
		info, err := os.Stat(filepath.Join(secretsDir, name))
		if err != nil {
			t.Fatalf("missing secret %s: %v", name, err)
		}
		if info.Mode().Perm() != 0o400 {
			t.Errorf("%s mode = %o, want 0400", name, info.Mode().Perm())
		}
		if uidByFile[name] != want {
			t.Errorf("%s uid = %d, want %d", name, uidByFile[name], want)
		}
	}

	sqlBytes, err := os.ReadFile(filepath.Join(secretsDir, selfupdate.FileInitDB))
	if err != nil {
		t.Fatal(err)
	}
	sql := string(sqlBytes)
	if !strings.Contains(sql, "CREATE ROLE acme_shop_app") || !strings.Contains(sql, "ALTER DEFAULT PRIVILEGES FOR ROLE acme_shop_owner") {
		t.Fatalf("unexpected initdb.sql: %s", sql)
	}

	envBytes, err := os.ReadFile(filepath.Join(appDir, selfupdate.FileEnv))
	if err != nil {
		t.Fatal(err)
	}
	envText := string(envBytes)
	for _, wantLine := range []string{
		"APP_IMAGE=" + testImage + "@" + testDigest,
		"APP_DOMAIN=app.example.com",
		"SUPERVISOR_IMAGE=" + supervisorRef,
		"LAN_ADDRESS=127.0.0.1",
	} {
		if !strings.Contains(envText, wantLine) {
			t.Errorf(".env missing %q in:\n%s", wantLine, envText)
		}
	}

	owner1, _ := os.ReadFile(filepath.Join(secretsDir, selfupdate.SecretDBOwner))
	sup1, _ := os.ReadFile(filepath.Join(secretsDir, selfupdate.SecretSupervisorToken))

	dockerCfgPath := filepath.Join(appDir, "docker", "config.json")
	dockerCfgInfo, err := os.Stat(dockerCfgPath)
	if err != nil {
		t.Fatalf("missing docker/config.json: %v", err)
	}
	if dockerCfgInfo.Mode().Perm() != 0o600 {
		t.Errorf("docker/config.json mode = %o, want 0600", dockerCfgInfo.Mode().Perm())
	}
	if uidByFile["config.json"] != 0 {
		t.Errorf("docker/config.json uid = %d, want 0", uidByFile["config.json"])
	}
	dockerCfgBytes, err := os.ReadFile(dockerCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	wantAuth := base64.StdEncoding.EncodeToString([]byte("x:gh-secret"))
	if !strings.Contains(string(dockerCfgBytes), `"ghcr.io"`) || !strings.Contains(string(dockerCfgBytes), wantAuth) {
		t.Errorf("unexpected docker/config.json: %s", string(dockerCfgBytes))
	}

	if _, err := selfupdate.Install(cfg); err != nil {
		t.Fatalf("second Install failed: %v", err)
	}
	owner2, _ := os.ReadFile(filepath.Join(secretsDir, selfupdate.SecretDBOwner))
	sup2, _ := os.ReadFile(filepath.Join(secretsDir, selfupdate.SecretSupervisorToken))
	if string(owner1) != string(owner2) || string(sup1) != string(sup2) {
		t.Fatal("expected second Install to preserve generated database and supervisor secrets")
	}
}

func TestInstall_Unhealthy(t *testing.T) {
	pub, priv, _ := asym.GenerateKeyPair()
	rel := buildInstallRelease(t, pub, priv)
	root := t.TempDir()
	clk := &clock{}
	eng := &fakeEngine{
		healthy: false,
		logs:    map[string]string{selfupdate.ServiceApp: "fatal: bind error"},
	}
	var logBuf bytes.Buffer

	cfg := selfupdate.InstallConfig{
		Repo:               "acme/shop",
		Root:               root,
		PublicKey:          base64.StdEncoding.EncodeToString(pub),
		GitHubToken:        "gh",
		TunnelToken:        "tun",
		DNSToken:           "dns",
		Releases:           rel,
		SupervisorReleases: supervisorRelease(supervisorRef, "signed"),
		VerifyRelease:      signedBy,
		Engine:             func(string) selfupdate.Engine { return eng },
		Up:                 func(string, ...string) error { return nil },
		Chown:              func(string, int, int) error { return nil },
		Log:                &logBuf,
		Wait:               6 * time.Second,
		Every:              3 * time.Second,
		Now:                clk.Now,
		Sleep:              clk.Sleep,
	}
	_, err := selfupdate.Install(cfg)
	if !errors.Is(err, selfupdate.ErrUnhealthy) {
		t.Fatalf("got %v, want ErrUnhealthy", err)
	}
	if !strings.Contains(logBuf.String(), "fatal: bind error") {
		t.Errorf("expected app logs in output, got:\n%s", logBuf.String())
	}
	if _, err := os.Stat(filepath.Join(root, "acme-shop", selfupdate.FileState)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no state.json on unhealthy install, got %v", err)
	}
}

func TestInstall_WaitsForDBHealthyBeforeMigrate(t *testing.T) {
	pub, priv, _ := asym.GenerateKeyPair()
	rel := buildInstallRelease(t, pub, priv)
	root := t.TempDir()
	clk := &clock{}
	eng := &fakeEngine{healthy: true, dbHealthyAfter: 3}
	var logBuf bytes.Buffer

	cfg := selfupdate.InstallConfig{
		Repo:               "acme/shop",
		Root:               root,
		PublicKey:          base64.StdEncoding.EncodeToString(pub),
		GitHubToken:        "gh",
		TunnelToken:        "tun",
		DNSToken:           "dns",
		Releases:           rel,
		SupervisorReleases: supervisorRelease(supervisorRef, "signed"),
		VerifyRelease:      signedBy,
		Engine:             func(string) selfupdate.Engine { return eng },
		Up:                 func(string, ...string) error { return nil },
		Chown:              func(string, int, int) error { return nil },
		Log:                &logBuf,
		Wait:               10 * time.Second,
		Every:              time.Second,
		Now:                clk.Now,
		Sleep:              clk.Sleep,
	}
	if _, err := selfupdate.Install(cfg); err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	if eng.dbHealthCalls != 3 {
		t.Errorf("dbHealthCalls = %d, want 3", eng.dbHealthCalls)
	}
	// Verify all 3 service_healthy db checks happened before migrate
	migrateIdx := -1
	lastDBCheckIdx := -1
	for i, c := range eng.calls {
		if c == "service_healthy db" {
			lastDBCheckIdx = i
		}
		if strings.HasPrefix(c, "migrate ") {
			migrateIdx = i
		}
	}
	if migrateIdx < 0 || lastDBCheckIdx < 0 || lastDBCheckIdx > migrateIdx {
		t.Fatalf("expected db health checks before migrate, calls = %v", eng.calls)
	}
	out := logBuf.String()
	for _, stage := range []string{"release verified:", "pulling image", "starting database", "database healthy (2s)", "running migrations", "starting services", "app healthy (0s)"} {
		if !strings.Contains(out, stage) {
			t.Errorf("log missing %q:\n%s", stage, out)
		}
	}
}

func TestInstall_DBUnhealthyLogsDB(t *testing.T) {
	pub, priv, _ := asym.GenerateKeyPair()
	rel := buildInstallRelease(t, pub, priv)
	root := t.TempDir()
	clk := &clock{}
	eng := &fakeEngine{
		healthy:     true,
		dbUnhealthy: true,
		logs:        map[string]string{selfupdate.ServiceDB: "postgres: initdb failed"},
	}
	var logBuf bytes.Buffer

	cfg := selfupdate.InstallConfig{
		Repo:               "acme/shop",
		Root:               root,
		PublicKey:          base64.StdEncoding.EncodeToString(pub),
		GitHubToken:        "gh",
		TunnelToken:        "tun",
		DNSToken:           "dns",
		Releases:           rel,
		SupervisorReleases: supervisorRelease(supervisorRef, "signed"),
		VerifyRelease:      signedBy,
		Engine:             func(string) selfupdate.Engine { return eng },
		Up:                 func(string, ...string) error { return nil },
		Chown:              func(string, int, int) error { return nil },
		Log:                &logBuf,
		Wait:               6 * time.Second,
		Every:              3 * time.Second,
		Now:                clk.Now,
		Sleep:              clk.Sleep,
	}
	_, err := selfupdate.Install(cfg)
	if !errors.Is(err, selfupdate.ErrDBUnhealthy) {
		t.Fatalf("got %v, want ErrDBUnhealthy", err)
	}
	for _, c := range eng.calls {
		if strings.HasPrefix(c, "migrate ") {
			t.Fatalf("migrate must not run when db is unhealthy: %v", eng.calls)
		}
	}
	if !strings.Contains(logBuf.String(), "postgres: initdb failed") {
		t.Errorf("expected db logs in output, got:\n%s", logBuf.String())
	}
}

func TestExistingAppDir(t *testing.T) {
	root := t.TempDir()
	if got := selfupdate.ExistingAppDir(root, "acme/shop"); got != "" {
		t.Fatalf("empty root: got %q, want empty", got)
	}
	appDir := filepath.Join(root, "acme-shop")
	os.MkdirAll(appDir, 0o700)
	compose, err := selfupdate.ComposeFile(selfupdate.App{Name: "acme-shop", Domain: "app.example.com", Repo: "acme/shop"})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(appDir, selfupdate.FileCompose), compose, 0o600)
	if got := selfupdate.ExistingAppDir(root, "acme/shop"); got != appDir {
		t.Fatalf("got %q, want %q", got, appDir)
	}
}

// D39: the install leaves one sudoers line for whoever ran sudo, allowing exactly this install and nothing else,
// validated before it is put in place.
func TestInstall_LeavesTheTypedSudoRule(t *testing.T) {
	pub, priv, err := asym.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	sudoers := t.TempDir()
	var checked string
	cfg := selfupdate.InstallConfig{
		Repo:               "acme/shop",
		Root:               t.TempDir(),
		PublicKey:          base64.StdEncoding.EncodeToString(pub),
		GitHubToken:        "gh-secret",
		TunnelToken:        "tun-secret",
		DNSToken:           "dns-secret",
		Releases:           buildInstallRelease(t, pub, priv),
		SupervisorReleases: supervisorRelease(supervisorRef, "signed"),
		VerifyRelease:      signedBy,
		Engine:             func(string) selfupdate.Engine { return &fakeEngine{healthy: true} },
		Up:                 func(string, ...string) error { return nil },
		Chown:              func(string, int, int) error { return nil },
		Wait:               10 * time.Second,
		Every:              time.Second,
		Sleep:              func(time.Duration) {},
		SudoUser:           "deploy",
		SudoersDir:         sudoers,
		CheckSudoers: func(path string) error {
			b, _ := os.ReadFile(path)
			checked = string(b)
			return nil
		},
		CheckBinary: func(path string) error {
			if path != selfupdate.BinPath {
				t.Errorf("checked %q, want the binary the rule names", path)
			}
			return nil
		},
	}
	if _, err := selfupdate.Install(cfg); err != nil {
		t.Fatal(err)
	}
	want := "deploy ALL=(root) NOPASSWD: /usr/local/bin/selfupdate install acme/shop\n"
	entries, _ := os.ReadDir(sudoers)
	if len(entries) != 1 || strings.Contains(entries[0].Name(), ".") {
		t.Fatalf("sudoers.d = %v, want one file without a dot (sudo skips those)", entries)
	}
	info, _ := entries[0].Info()
	got, _ := os.ReadFile(filepath.Join(sudoers, entries[0].Name()))
	if string(got) != want || checked != want || info.Mode().Perm() != 0o440 {
		t.Fatalf("rule = %q (checked %q, mode %v), want %q 0440", got, checked, info.Mode().Perm(), want)
	}

	// S1: a binary someone else can replace never gets a NOPASSWD line.
	cfg.SudoersDir = t.TempDir()
	cfg.CheckBinary = func(string) error { return selfupdate.ErrBinaryWritable }
	if _, err := selfupdate.Install(cfg); !errors.Is(err, selfupdate.ErrBinaryWritable) {
		t.Fatalf("writable binary: err = %v, want ErrBinaryWritable", err)
	}
	if entries, _ := os.ReadDir(cfg.SudoersDir); len(entries) != 0 {
		t.Fatalf("writable binary: sudoers.d = %v, want empty", entries)
	}
	cfg.CheckBinary = func(string) error { return nil }

	// root itself, or a name that is not a plain user, never gets a line.
	for _, user := range []string{"root", "evil ALL=(ALL) ALL"} {
		cfg.SudoUser, cfg.SudoersDir = user, t.TempDir()
		_, err := selfupdate.Install(cfg)
		entries, _ := os.ReadDir(cfg.SudoersDir)
		if len(entries) != 0 || (user != "root" && !errors.Is(err, selfupdate.ErrSudoUser)) {
			t.Fatalf("SudoUser %q: err = %v, files = %v", user, err, entries)
		}
	}
}
