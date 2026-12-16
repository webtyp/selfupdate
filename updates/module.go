package updates

import (
	"webtyp.com/crud"
	"webtyp.com/model"
	"webtyp.com/orm"
)

// Module serves the app-side "Updates" screen, commands, and periodic check task.
// Example: mod, err := updates.New(db, ids, backend.NewSupervisorClient(backend.SupervisorURL, tok), d.SignedInBrowserCount, d.TenantID)
type Module struct {
	service              UpdateService
	signedInBrowserCount func() int
	store                crud.Store
	tenantID             string
}

// New builds the updates module. db, ids, service, and signedInBrowserCount are required.
func New(db *orm.DB, ids model.IDGenerator, service UpdateService, signedInBrowserCount func() int, tenantID string) (*Module, error) {
	if service == nil {
		return nil, ErrNoUpdateService
	}
	if signedInBrowserCount == nil {
		return nil, ErrNoSignedInBrowserCount
	}
	if db == nil || ids == nil {
		return nil, ErrNoDatabase
	}
	return &Module{
		service:              service,
		signedInBrowserCount: signedInBrowserCount,
		store:                orm.TenantStore(db, tenantID, ids),
		tenantID:             tenantID,
	}, nil
}
