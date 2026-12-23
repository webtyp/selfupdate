package tests

import (
	"testing"

	"webtyp.com/crud"
	"webtyp.com/ddl"
	"webtyp.com/model"
	"webtyp.com/orm"
	"webtyp.com/selfupdate/updates"
	"webtyp.com/selfupdate/updates/migrate"
	"webtyp.com/sqlite"
)

// The memory store accepts any table, so the Apply tests above passed while production answered
// `relation "software_update_apply" does not exist`. Here the same press runs on SQL after the module's migration.
func TestUpdates_ApplyIsSavedOnSQLAfterTheMigration(t *testing.T) {
	conn, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	compiler, ok := conn.(ddl.Compiler)
	if !ok {
		t.Fatal("the sqlite connection does not compile DDL")
	}
	if err := migrate.Migrate(conn, compiler); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	svc := &fakeUpdateService{
		status: updates.UpdateStatus{RunningVersion: "v1.2.0", WaitingVersion: "v1.3.0", Phase: "available"},
	}
	mod, err := updates.New(orm.New(conn), &fakeIDGen{}, svc, func() int { return 1 }, "t1")
	if err != nil {
		t.Fatal(err)
	}
	caller := crud.LoopbackActingAs(nil, "u1", mod)
	for _, op := range []struct {
		entity string
		record model.Model
	}{
		{"software_update_check", &updates.SoftwareUpdateCheck{}},
		{"software_update_apply", &updates.SoftwareUpdateApply{}},
	} {
		var callErr error
		caller.Call(routerOp(model.Create, op.entity), &crud.CreateArgs{Records: []model.Model{op.record}}, nil, func(e error) { callErr = e })
		if callErr != nil {
			t.Fatalf("%s Create on SQL: %v", op.entity, callErr)
		}
	}
	if svc.applied != 1 {
		t.Fatalf("applied = %d, want 1", svc.applied)
	}
}
