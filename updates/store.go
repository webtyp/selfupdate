package updates

import "webtyp.com/crud"

// StoreSoftwareUpdateCheck returns the tenant-scoped store for software_update_check records.
func (m *Module) StoreSoftwareUpdateCheck() crud.Store { return m.store }

// StoreSoftwareUpdateApply returns the tenant-scoped store for software_update_apply records.
func (m *Module) StoreSoftwareUpdateApply() crud.Store { return m.store }
