package tests

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"webtyp.com/crud"
	"webtyp.com/model"
	"webtyp.com/orm"
	"webtyp.com/router"
	"webtyp.com/selfupdate/updates"
	updatesbackend "webtyp.com/selfupdate/updates/backend"
	updatesui "webtyp.com/selfupdate/updates/ui"
	"webtyp.com/storage/mem"
	"webtyp.com/time"
	"webtyp.com/view"
)

type fakeIDGen struct{ n int }

func (g *fakeIDGen) NewID() string {
	g.n++
	return "id-" + string(rune('0'+g.n))
}

func routerOp(action model.Action, entity string) router.Operation {
	return router.Operation{Module: updates.ModelName, Entity: entity, Action: action}
}

func newUpdatesModule(t *testing.T, svc updates.UpdateService, signedIn func() int) *updates.Module {
	t.Helper()
	mod, err := updates.New(orm.New(mem.New()), &fakeIDGen{}, svc, signedIn, "t1")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return mod
}

type fakeUpdateService struct {
	status  updates.UpdateStatus
	err     error
	applied int
	checked int
}

func (f *fakeUpdateService) UpdateStatus() (updates.UpdateStatus, error) {
	if f.err != nil {
		return updates.UpdateStatus{}, f.err
	}
	return f.status, nil
}

func (f *fakeUpdateService) CheckForUpdate() error {
	f.checked++
	return f.err
}

func (f *fakeUpdateService) ApplyUpdate() error {
	if f.err != nil {
		return f.err
	}
	if f.status.Phase != "available" && f.status.WaitingVersion == "" {
		return updates.ErrNothingPending
	}
	f.applied++
	return nil
}

func TestUpdates_ReadReturnsStatus(t *testing.T) {
	svc := &fakeUpdateService{
		status: updates.UpdateStatus{RunningVersion: "v1.2.0", WaitingVersion: "v1.3.0", Phase: "available"},
	}
	mod := newUpdatesModule(t, svc, func() int { return 0 })
	caller := crud.LoopbackActingAs(nil, "u1", mod)
	var list updates.SoftwareUpdateList
	var callErr error
	caller.Call(routerOp(model.Read, "software_update"), &crud.ReadArgs{}, &list, func(e error) { callErr = e })
	if callErr != nil {
		t.Fatalf("Read: %v", callErr)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 row, got %d", len(list))
	}
	got := list[0]
	if got.Version != "v1.2.0" || got.Available != "v1.3.0" || got.Phase != "available" {
		t.Fatalf("unexpected row: %+v", got)
	}
}

func TestUpdates_ReadWhenUpdateServiceDown(t *testing.T) {
	svc := &fakeUpdateService{err: errors.New("dial")}
	mod := newUpdatesModule(t, svc, func() int { return 0 })
	caller := crud.LoopbackActingAs(nil, "u1", mod)
	var list updates.SoftwareUpdateList
	var callErr error
	caller.Call(routerOp(model.Read, "software_update"), &crud.ReadArgs{}, &list, func(e error) { callErr = e })
	if callErr == nil || !strings.Contains(callErr.Error(), updates.ErrUpdateServiceDown.Error()) {
		t.Fatalf("err = %v, want ErrUpdateServiceDown", callErr)
	}
}

func TestUpdates_TaskAppliesWhenNobodyIsSignedIn(t *testing.T) {
	svc := &fakeUpdateService{
		status: updates.UpdateStatus{RunningVersion: "v1.2.0", WaitingVersion: "v1.3.0", Phase: "available"},
	}
	signedInBrowsers := 0
	mod := newUpdatesModule(t, svc, func() int { return signedInBrowsers })
	tasks := mod.Tasks()
	if len(tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(tasks))
	}
	if err := tasks[0].Run(time.Unix(1000)); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	if svc.applied != 1 {
		t.Fatalf("applied = %d, want 1", svc.applied)
	}
}

func TestUpdates_TaskWaitsWhileSomeoneIsSignedIn(t *testing.T) {
	svc := &fakeUpdateService{
		status: updates.UpdateStatus{RunningVersion: "v1.2.0", WaitingVersion: "v1.3.0", Phase: "available"},
	}
	signedInBrowsers := 3
	mod := newUpdatesModule(t, svc, func() int { return signedInBrowsers })
	if err := mod.Tasks()[0].Run(time.Unix(1000)); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	if svc.applied != 0 {
		t.Fatalf("applied = %d, want 0", svc.applied)
	}
}

func TestUpdates_ApplyButtonWorksWhileSomeoneIsSignedIn(t *testing.T) {
	svc := &fakeUpdateService{
		status: updates.UpdateStatus{RunningVersion: "v1.2.0", WaitingVersion: "v1.3.0", Phase: "available"},
	}
	signedInBrowsers := 3
	mod := newUpdatesModule(t, svc, func() int { return signedInBrowsers })
	caller := crud.LoopbackActingAs(nil, "u1", mod)
	var callErr error
	caller.Call(routerOp(model.Create, "software_update_apply"), &crud.CreateArgs{Records: []model.Model{&updates.SoftwareUpdateApply{Id: "a1"}}}, nil, func(e error) { callErr = e })
	if callErr != nil {
		t.Fatalf("Apply Create: %v", callErr)
	}
	if svc.applied != 1 {
		t.Fatalf("applied = %d, want 1", svc.applied)
	}
}

func TestUpdates_ApplyNothingPending(t *testing.T) {
	svc := &fakeUpdateService{
		status: updates.UpdateStatus{RunningVersion: "v1.2.0", Phase: "idle"},
	}
	mod := newUpdatesModule(t, svc, func() int { return 0 })
	caller := crud.LoopbackActingAs(nil, "u1", mod)
	var callErr error
	caller.Call(routerOp(model.Create, "software_update_apply"), &crud.CreateArgs{Records: []model.Model{&updates.SoftwareUpdateApply{Id: "a2"}}}, nil, func(e error) { callErr = e })
	if callErr == nil || !strings.Contains(callErr.Error(), updates.ErrNothingPending.Error()) {
		t.Fatalf("err = %v, want ErrNothingPending", callErr)
	}
	if svc.applied != 0 {
		t.Fatalf("applied = %d, want 0", svc.applied)
	}
}

func TestUpdates_SupervisorClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"version":"v1","phase":"idle"}`))
	}))
	defer srv.Close()

	okClient := updatesbackend.NewSupervisorClient(srv.URL, "tok")
	st, err := okClient.UpdateStatus()
	if err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}
	if st.RunningVersion != "v1" || st.Phase != "idle" {
		t.Fatalf("unexpected status: %+v", st)
	}

	badClient := updatesbackend.NewSupervisorClient(srv.URL, "wrong")
	_, err = badClient.UpdateStatus()
	if !errors.Is(err, updates.ErrUpdateServiceDown) {
		t.Fatalf("bad token err = %v, want ErrUpdateServiceDown", err)
	}
}

func TestUpdates_ScreensValidate(t *testing.T) {
	screens := updatesui.Screens(view.BrowserDeps{})
	if len(screens) == 0 {
		t.Fatal("expected at least one screen")
	}
	for _, s := range screens {
		if err := s.Validate(); err != nil {
			t.Fatalf("screen %q Validate: %v", s.ID, err)
		}
	}
}

// C12: a development server has no supervisor (no SUPERVISOR_TOKEN): no periodic check that would log «the update
// service does not answer» every 5 minutes. Under the supervisor the check runs.
func TestUpdates_NoPeriodicCheckWithoutASupervisor(t *testing.T) {
	dev := newUpdatesModule(t, updatesbackend.NewSupervisorClient(updatesbackend.SupervisorURL, ""), func() int { return 0 })
	if tasks := dev.Tasks(); len(tasks) != 0 {
		t.Fatalf("development: want no task, got %d", len(tasks))
	}
	prod := newUpdatesModule(t, updatesbackend.NewSupervisorClient(updatesbackend.SupervisorURL, "token"), func() int { return 0 })
	if tasks := prod.Tasks(); len(tasks) != 1 {
		t.Fatalf("under the supervisor: want the check, got %d", len(tasks))
	}
}
