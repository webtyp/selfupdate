package tests

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"webtyp.com/selfupdate"
)

func TestRestore_StepsInOrder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mjosefa-cms")
	backups := filepath.Join(dir, selfupdate.DirBackups)
	if err := os.MkdirAll(backups, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(backups, "seed.sql"), []byte("SELECT 1;"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	eng := &fakeEngine{healthy: true}
	applier := selfupdate.Applier{
		Engine: eng,
		Dir:    dir,
		Now:    func() time.Time { return time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC) },
		Sleep:  func(time.Duration) {},
	}
	st := selfupdate.State{Version: "v1.0.0", Image: "ghcr.io/acme/app@sha256:1111"}
	if err := applier.Restore(st, "seed.sql"); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	want := []string{
		"backup",
		"stop " + selfupdate.ServiceApp,
		"recreate_db",
		"load_sql",
		"load_sql",
		"migrate " + st.Image,
		"switch " + st.Image,
		"healthy",
	}
	if !reflect.DeepEqual(eng.calls, want) {
		t.Fatalf("calls = %v, want %v", eng.calls, want)
	}
	if len(eng.loadedSQL) != 2 || eng.loadedSQL[0] != "SELECT 1;" {
		t.Fatalf("first LoadSQL = %q", eng.loadedSQL)
	}
	if !strings.Contains(eng.loadedSQL[1], "mjosefa_cms_app") {
		t.Fatalf("second LoadSQL missing grants for mjosefa_cms_app: %q", eng.loadedSQL[1])
	}
}

func TestRestore_FailedLoadPutsBackPreviousDatabase(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	backups := filepath.Join(dir, selfupdate.DirBackups)
	if err := os.MkdirAll(backups, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(backups, "bad.sql"), []byte("BROKEN"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	eng := &fakeEngine{
		healthy:       true,
		loadSQLFailOn: 1,
		loadSQLErr:    errors.New("psql syntax error"),
	}
	applier := selfupdate.Applier{
		Engine: eng,
		Dir:    dir,
		Now:    func() time.Time { return time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC) },
		Sleep:  func(time.Duration) {},
	}
	st := selfupdate.State{Version: "v1.0.0", Image: "ghcr.io/acme/app@sha256:1111"}
	err := applier.Restore(st, "bad.sql")
	if !errors.Is(err, selfupdate.ErrRestoreFailed) {
		t.Fatalf("err = %v, want ErrRestoreFailed", err)
	}

	want := []string{
		"backup",
		"stop " + selfupdate.ServiceApp,
		"recreate_db",
		"load_sql",
		"recreate_db",
		"load_sql",
		"load_sql",
		"migrate " + st.Image,
		"switch " + st.Image,
	}
	if !reflect.DeepEqual(eng.calls, want) {
		t.Fatalf("calls = %v, want %v", eng.calls, want)
	}
	if len(eng.loadedSQL) < 2 || eng.loadedSQL[1] != "dump" {
		t.Fatalf("rescue LoadSQL should load backup dump, got %v", eng.loadedSQL)
	}
}

func TestRestore_RejectsFileOutsideBackups(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	if err := os.MkdirAll(filepath.Join(dir, selfupdate.DirBackups), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	eng := &fakeEngine{healthy: true}
	applier := selfupdate.Applier{Engine: eng, Dir: dir}

	for _, bad := range []string{"../x.sql", "x.dump", "missing.sql"} {
		err := applier.Restore(selfupdate.State{}, bad)
		if !errors.Is(err, selfupdate.ErrRestoreFileNotInBackups) {
			t.Fatalf("Restore(%q) = %v, want ErrRestoreFileNotInBackups", bad, err)
		}
	}
	if len(eng.calls) != 0 {
		t.Fatalf("expected 0 engine calls, got %v", eng.calls)
	}
}

type blockingReleases struct {
	fakeReleases
	started chan struct{}
	release chan struct{}
}

func (b blockingReleases) Latest() (selfupdate.Release, error) {
	close(b.started)
	<-b.release
	return selfupdate.Release{}, errors.New("cancelled")
}

func TestRestore_BusyWhileApplying(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, selfupdate.FileState)
	if err := (selfupdate.State{Version: "v1.0.0"}).Save(statePath); err != nil {
		t.Fatalf("Save: %v", err)
	}

	eng := &fakeEngine{healthy: true}
	started := make(chan struct{})
	release := make(chan struct{})
	sup := selfupdate.NewSupervisor(
		selfupdate.Checker{Releases: blockingReleases{started: started, release: release}},
		selfupdate.Applier{Engine: eng, Dir: dir},
		statePath,
	)
	go sup.Check()
	<-started

	err := sup.Restore("seed.sql")
	close(release)
	if !errors.Is(err, selfupdate.ErrBusy) {
		t.Fatalf("Restore while busy = %v, want ErrBusy", err)
	}
}

func TestHandler_Restore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	backups := filepath.Join(dir, selfupdate.DirBackups)
	if err := os.MkdirAll(backups, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(backups, "seed.sql"), []byte("SELECT 1;"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	statePath := filepath.Join(dir, selfupdate.FileState)
	if err := (selfupdate.State{Version: "v1.0.0", Image: "ghcr.io/acme/app@sha256:1111"}).Save(statePath); err != nil {
		t.Fatalf("Save: %v", err)
	}

	eng := &fakeEngine{healthy: true}
	sup := selfupdate.NewSupervisor(selfupdate.Checker{}, selfupdate.Applier{Engine: eng, Dir: dir, Sleep: func(time.Duration) {}}, statePath)
	h := sup.Handler(selfupdate.Tokens{App: "app", Restore: "tok"})

	reqNoTok := httptest.NewRequest(http.MethodPost, selfupdate.PathRestore, bytes.NewBufferString(`{"file":"seed.sql"}`))
	recNoTok := httptest.NewRecorder()
	h.ServeHTTP(recNoTok, reqNoTok)
	if recNoTok.Code != http.StatusUnauthorized {
		t.Fatalf("without token: status = %d, want 401", recNoTok.Code)
	}

	// S4: the app container holds the app token; it must never restore.
	reqApp := httptest.NewRequest(http.MethodPost, selfupdate.PathRestore, bytes.NewBufferString(`{"file":"seed.sql"}`))
	reqApp.Header.Set("Authorization", "Bearer app")
	recApp := httptest.NewRecorder()
	h.ServeHTTP(recApp, reqApp)
	if recApp.Code != http.StatusUnauthorized {
		t.Fatalf("with the app token: status = %d, want 401", recApp.Code)
	}

	reqOK := httptest.NewRequest(http.MethodPost, selfupdate.PathRestore, bytes.NewBufferString(`{"file":"seed.sql"}`))
	reqOK.Header.Set("Authorization", "Bearer tok")
	recOK := httptest.NewRecorder()
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("with token: status = %d, want 200 (%s)", recOK.Code, recOK.Body.String())
	}
}

func TestInitDBSQL_SameTextAfterSplit(t *testing.T) {
	got := selfupdate.InitDBSQL("acme_shop", "pw'1")
	want := "CREATE ROLE acme_shop_app WITH LOGIN PASSWORD 'pw''1';\n" + selfupdate.AppUserGrantsSQL("acme_shop")
	if got != want {
		t.Fatalf("InitDBSQL mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}
