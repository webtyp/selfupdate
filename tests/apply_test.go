package tests

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"webtyp.com/update"

	"webtyp.com/selfupdate"
)

type fakeEngine struct {
	calls          []string
	loadedSQL      []string
	loadedImage    []byte
	backupErr      error
	pullErr        error
	migrateErr     error
	switchErrFor   string
	switchErr      error
	stopErr        error
	recreateErr    error
	loadSQLFailOn  int // 1-based call index to fail; 0 = never
	loadSQLErr     error
	loadSQLCalls   int
	healthy        bool
	dbUnhealthy    bool
	dbHealthyAfter int
	dbHealthCalls  int
	logs           map[string]string
}

func (e *fakeEngine) Backup(w io.Writer) error {
	e.calls = append(e.calls, "backup")
	if e.backupErr != nil {
		return e.backupErr
	}
	_, err := w.Write([]byte("dump"))
	return err
}

func (e *fakeEngine) Pull(ref string) error {
	e.calls = append(e.calls, "pull "+ref)
	return e.pullErr
}

func (e *fakeEngine) Load(r io.Reader) error {
	data, err := io.ReadAll(r)
	e.calls = append(e.calls, "load")
	e.loadedImage = data
	return err
}

func (e *fakeEngine) Migrate(ref string) error {
	e.calls = append(e.calls, "migrate "+ref)
	return e.migrateErr
}

func (e *fakeEngine) Switch(ref string) error {
	e.calls = append(e.calls, "switch "+ref)
	if e.switchErrFor == ref {
		return e.switchErr
	}
	return nil
}

func (e *fakeEngine) Healthy() bool {
	e.calls = append(e.calls, "healthy")
	return e.healthy
}

func (e *fakeEngine) ServiceHealthy(service string) bool {
	e.calls = append(e.calls, "service_healthy "+service)
	if service == selfupdate.ServiceDB {
		e.dbHealthCalls++
		if e.dbUnhealthy {
			return false
		}
		if e.dbHealthyAfter > 0 {
			return e.dbHealthCalls >= e.dbHealthyAfter
		}
	}
	return true
}

func (e *fakeEngine) Logs(service string, _ int) string {
	e.calls = append(e.calls, "logs "+service)
	return e.logs[service]
}

func (e *fakeEngine) StopService(service string) error {
	e.calls = append(e.calls, "stop "+service)
	return e.stopErr
}

func (e *fakeEngine) RecreateEmptyDatabase() error {
	e.calls = append(e.calls, "recreate_db")
	return e.recreateErr
}

func (e *fakeEngine) LoadSQL(r io.Reader) error {
	e.loadSQLCalls++
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	e.loadedSQL = append(e.loadedSQL, string(data))
	e.calls = append(e.calls, "load_sql")
	if e.loadSQLFailOn > 0 && e.loadSQLCalls == e.loadSQLFailOn {
		return e.loadSQLErr
	}
	return nil
}

func defaultManifest() update.Manifest {
	return update.Manifest{
		Version:       "v1.2.0",
		Image:         "ghcr.io/acme/shop",
		Digest:        "sha256:1111111111111111111111111111111111111111111111111111111111111111",
		ComposeDigest: update.Digest([]byte("name: new\n")),
	}
}

func defaultUpdate() selfupdate.Update {
	return selfupdate.Update{
		Manifest: defaultManifest(),
		Compose:  []byte("name: new\n"),
	}
}

func defaultState() selfupdate.State {
	return selfupdate.State{
		Version: "v1.1.0",
		Image:   "ghcr.io/acme/shop@sha256:0000000000000000000000000000000000000000000000000000000000000000",
	}
}

type clock struct {
	now time.Time
}

func (c *clock) Now() time.Time {
	if c.now.IsZero() {
		c.now = time.Date(2023, 1, 1, 12, 0, 0, 0, time.UTC)
	}
	return c.now
}

func (c *clock) Sleep(d time.Duration) {
	c.now = c.Now().Add(d)
}

func TestApply_Healthy(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("name: old\n"), 0o600)
	eng := &fakeEngine{healthy: true}
	clk := &clock{}
	applier := selfupdate.Applier{
		Engine: eng,
		Dir:    dir,
		Wait:   10 * time.Second,
		Every:  time.Second,
		Now:    clk.Now,
		Sleep:  clk.Sleep,
	}
	u := defaultUpdate()
	m := u.Manifest
	s := defaultState()
	next, err := applier.Apply(s, u)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	newCompose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	if string(newCompose) != "name: new\n" {
		t.Errorf("expected new compose, got %q", string(newCompose))
	}
	prevCompose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml.prev"))
	if string(prevCompose) != "name: old\n" {
		t.Errorf("expected prev compose, got %q", string(prevCompose))
	}

	newRef := m.Reference()
	expectedCalls := []string{"backup", "pull " + newRef, "migrate " + newRef, "switch " + newRef, "healthy"}
	if !reflect.DeepEqual(eng.calls, expectedCalls) {
		t.Errorf("expected calls %v, got %v", expectedCalls, eng.calls)
	}

	expectedNext := selfupdate.State{
		Version:         "v1.2.0",
		Image:           newRef,
		PreviousVersion: "v1.1.0",
		PreviousImage:   s.Image,
	}
	if !reflect.DeepEqual(next, expectedNext) {
		t.Errorf("expected state %v, got %v", expectedNext, next)
	}

	saved, err := selfupdate.LoadState(filepath.Join(dir, selfupdate.FileState))
	if err != nil {
		t.Fatalf("failed to load state: %v", err)
	}
	if !reflect.DeepEqual(saved, expectedNext) {
		t.Errorf("expected saved state %v, got %v", expectedNext, saved)
	}

	backups, _ := os.ReadDir(filepath.Join(dir, selfupdate.DirBackups))
	if len(backups) != 1 || !strings.HasSuffix(backups[0].Name(), ".sql") {
		t.Fatalf("expected one .sql backup, got %v", backups)
	}
	content, _ := os.ReadFile(filepath.Join(dir, selfupdate.DirBackups, backups[0].Name()))
	if string(content) != "dump" {
		t.Errorf("expected backup content 'dump', got %q", content)
	}
}

func TestApply_BackupFails(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("name: old\n"), 0o600)
	expectedErr := errors.New("backup failed")
	eng := &fakeEngine{backupErr: expectedErr}
	applier := selfupdate.Applier{Engine: eng, Dir: dir}
	next, err := applier.Apply(defaultState(), defaultUpdate())
	if !errors.Is(err, expectedErr) {
		t.Errorf("expected error %v, got %v", expectedErr, err)
	}

	compose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	if string(compose) != "name: old\n" {
		t.Errorf("expected compose untouched, got %q", string(compose))
	}
	if len(eng.calls) != 1 || eng.calls[0] != "backup" {
		t.Errorf("expected calls [backup], got %v", eng.calls)
	}
	backups, _ := os.ReadDir(filepath.Join(dir, selfupdate.DirBackups))
	if len(backups) != 0 {
		t.Errorf("expected no backups, got %v", backups)
	}
	if _, err := os.Stat(filepath.Join(dir, selfupdate.FileState)); !errors.Is(err, os.ErrNotExist) {
		t.Error("expected no state.json")
	}
	if !reflect.DeepEqual(next, defaultState()) {
		t.Errorf("expected unchanged state, got %v", next)
	}
}

func TestApply_PullFails(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("name: old\n"), 0o600)
	expectedErr := errors.New("pull failed")
	eng := &fakeEngine{pullErr: expectedErr}
	applier := selfupdate.Applier{Engine: eng, Dir: dir}
	next, err := applier.Apply(defaultState(), defaultUpdate())
	if !errors.Is(err, expectedErr) {
		t.Errorf("expected error %v, got %v", expectedErr, err)
	}

	compose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	if string(compose) != "name: old\n" {
		t.Errorf("expected compose untouched, got %q", string(compose))
	}
	for _, call := range eng.calls {
		if strings.HasPrefix(call, "switch") {
			t.Errorf("unexpected switch call: %v", eng.calls)
		}
	}
	if !reflect.DeepEqual(next, defaultState()) {
		t.Errorf("expected unchanged state, got %v", next)
	}
}

func TestApply_Unhealthy(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("name: old\n"), 0o600)
	eng := &fakeEngine{healthy: false}
	clk := &clock{}
	applier := selfupdate.Applier{
		Engine: eng,
		Dir:    dir,
		Wait:   10 * time.Second,
		Every:  time.Second,
		Now:    clk.Now,
		Sleep:  clk.Sleep,
	}
	u := defaultUpdate()
	s := defaultState()
	next, err := applier.Apply(s, u)
	if !errors.Is(err, selfupdate.ErrUnhealthy) {
		t.Errorf("expected ErrUnhealthy, got %v", err)
	}

	restoredCompose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	if string(restoredCompose) != "name: old\n" {
		t.Errorf("expected restored compose, got %q", string(restoredCompose))
	}

	if len(eng.calls) < 3 || eng.calls[len(eng.calls)-1] != "switch "+s.Image {
		t.Errorf("expected switch <old> at the end, got calls: %v", eng.calls)
	}

	expectedNext := s
	expectedNext.Failed = []string{"v1.2.0"}

	if !reflect.DeepEqual(next, expectedNext) {
		t.Errorf("expected state %v, got %v", expectedNext, next)
	}

	saved, _ := selfupdate.LoadState(filepath.Join(dir, selfupdate.FileState))
	if !reflect.DeepEqual(saved, expectedNext) {
		t.Errorf("expected saved state %v, got %v", expectedNext, saved)
	}
}

func TestApply_MigrateFails(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("name: old\n"), 0o600)
	u := defaultUpdate()
	m := u.Manifest
	s := defaultState()
	fakeErr := errors.New("db disconnected")
	eng := &fakeEngine{migrateErr: fakeErr}
	clk := &clock{}
	applier := selfupdate.Applier{
		Engine: eng,
		Dir:    dir,
		Wait:   10 * time.Second,
		Every:  time.Second,
		Now:    clk.Now,
		Sleep:  clk.Sleep,
	}

	next, err := applier.Apply(s, u)
	if !errors.Is(err, selfupdate.ErrMigrate) {
		t.Errorf("Apply() err = %v, want ErrMigrate", err)
	}

	restoredCompose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	if string(restoredCompose) != "name: old\n" {
		t.Errorf("expected restored compose, got %q", string(restoredCompose))
	}
	if !strings.Contains(err.Error(), fakeErr.Error()) {
		t.Errorf("Apply() err = %v, want to contain %v", err, fakeErr)
	}

	expectedCalls := []string{"backup", "pull " + m.Reference(), "migrate " + m.Reference()}
	if !reflect.DeepEqual(eng.calls, expectedCalls) {
		t.Errorf("calls = %q, want %q", eng.calls, expectedCalls)
	}

	if next.Version != s.Version {
		t.Errorf("next.Version = %q, want %q", next.Version, s.Version)
	}
	if next.Image != s.Image {
		t.Errorf("next.Image = %q, want %q", next.Image, s.Image)
	}
	failedContains := false
	for _, f := range next.Failed {
		if f == m.Version {
			failedContains = true
		}
	}
	if !failedContains {
		t.Errorf("next.Failed = %q, want it to contain %q", next.Failed, m.Version)
	}

	saved, _ := selfupdate.LoadState(filepath.Join(dir, selfupdate.FileState))
	failedContainsSaved := false
	for _, f := range saved.Failed {
		if f == m.Version {
			failedContainsSaved = true
		}
	}
	if !failedContainsSaved {
		t.Errorf("saved.Failed = %q, want it to contain %q", saved.Failed, m.Version)
	}
}

func TestApply_SwitchFailsCountsAsUnhealthy(t *testing.T) {
	dir := t.TempDir()
	u := defaultUpdate()
	m := u.Manifest
	s := defaultState()
	switchErr := errors.New("switch failed")
	eng := &fakeEngine{switchErrFor: m.Reference(), switchErr: switchErr}
	clk := &clock{}
	applier := selfupdate.Applier{
		Engine: eng,
		Dir:    dir,
		Wait:   10 * time.Second,
		Every:  time.Second,
		Now:    clk.Now,
		Sleep:  clk.Sleep,
	}
	_, err := applier.Apply(s, u)
	if !errors.Is(err, selfupdate.ErrUnhealthy) {
		t.Errorf("expected ErrUnhealthy, got %v", err)
	}
	if !errors.Is(err, switchErr) {
		t.Errorf("expected switchErr, got %v", err)
	}
	if eng.calls[len(eng.calls)-1] != "switch "+s.Image {
		t.Errorf("expected rollback to old image, got %v", eng.calls)
	}
}

func TestApply_RollbackFails(t *testing.T) {
	dir := t.TempDir()
	u := defaultUpdate()
	s := defaultState()
	eng := &fakeEngine{healthy: false, switchErrFor: s.Image, switchErr: errors.New("rollback failed")}
	clk := &clock{}
	applier := selfupdate.Applier{
		Engine: eng,
		Dir:    dir,
		Wait:   10 * time.Second,
		Every:  time.Second,
		Now:    clk.Now,
		Sleep:  clk.Sleep,
	}
	_, err := applier.Apply(s, u)
	if !errors.Is(err, selfupdate.ErrUnhealthy) {
		t.Errorf("expected ErrUnhealthy, got %v", err)
	}
	if !errors.Is(err, selfupdate.ErrRollback) {
		t.Errorf("expected ErrRollback, got %v", err)
	}
}

func TestApply_FirstInstallUnhealthy(t *testing.T) {
	dir := t.TempDir()
	u := defaultUpdate()
	s := selfupdate.State{}
	eng := &fakeEngine{healthy: false}
	clk := &clock{}
	applier := selfupdate.Applier{
		Engine: eng,
		Dir:    dir,
		Wait:   10 * time.Second,
		Every:  time.Second,
		Now:    clk.Now,
		Sleep:  clk.Sleep,
	}
	next, err := applier.Apply(s, u)
	if !errors.Is(err, selfupdate.ErrUnhealthy) {
		t.Errorf("expected ErrUnhealthy, got %v", err)
	}

	newCompose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	if string(newCompose) != "name: new\n" {
		t.Errorf("expected new compose to stay, got %q", string(newCompose))
	}

	switchCount := 0
	for _, call := range eng.calls {
		if strings.HasPrefix(call, "switch") {
			switchCount++
		}
	}
	if switchCount > 1 {
		t.Errorf("expected no second switch, got calls: %v", eng.calls)
	}

	expectedNext := selfupdate.State{Failed: []string{"v1.2.0"}}
	if !reflect.DeepEqual(next, expectedNext) {
		t.Errorf("expected state %v, got %v", expectedNext, next)
	}
}

func TestApply_KeepsLastBackups(t *testing.T) {
	dir := t.TempDir()
	eng := &fakeEngine{healthy: true}
	clk := &clock{}
	applier := selfupdate.Applier{
		Engine: eng,
		Dir:    dir,
		Keep:   2,
		Now:    clk.Now,
		Sleep:  clk.Sleep,
	}
	u := defaultUpdate()
	s := defaultState()

	for _, version := range []string{"v1.2.0", "v1.3.0", "v1.4.0"} {
		u.Manifest.Version = version
		var err error
		if s, err = applier.Apply(s, u); err != nil {
			t.Fatal(err)
		}
		clk.Sleep(time.Hour)
	}

	backups, _ := os.ReadDir(filepath.Join(dir, selfupdate.DirBackups))
	if len(backups) != 2 {
		t.Errorf("expected 2 backups, got %d", len(backups))
	}
}

// The supervisor may hold a state read before `selfupdate install` switched the app: it must not switch it again, nor
// take it back to an older version.
func TestApply_LeavesAloneAnAppSomeoneElseSwitched(t *testing.T) {
	dir := t.TempDir()
	eng := &fakeEngine{healthy: true}
	applier := selfupdate.Applier{Engine: eng, Dir: dir}
	stale, u := defaultState(), defaultUpdate()

	same := selfupdate.State{Version: u.Manifest.Version, Image: u.Manifest.Reference()}
	if err := same.Save(filepath.Join(dir, selfupdate.FileState)); err != nil {
		t.Fatal(err)
	}
	if next, err := applier.Apply(stale, u); err != nil || next.Version != same.Version || len(eng.calls) != 0 {
		t.Fatalf("already there: %+v, %v, calls %v", next, err, eng.calls)
	}

	newer := selfupdate.State{Version: "v9.0.0", Image: u.Manifest.Reference()}
	if err := newer.Save(filepath.Join(dir, selfupdate.FileState)); err != nil {
		t.Fatal(err)
	}
	if next, err := applier.Apply(stale, u); !errors.Is(err, selfupdate.ErrBusy) || next.Version != "v9.0.0" || len(eng.calls) != 0 {
		t.Fatalf("a newer one is there: %+v, %v, calls %v", next, err, eng.calls)
	}
}
