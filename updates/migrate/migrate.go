package migrate

import (
	"webtyp.com/ddl"
	"webtyp.com/selfupdate/updates"
)

// Migrate reconciles the software_update_check and software_update_apply tables: who asked to check or apply an
// update, and when. software_update is the supervisor's live status, not a table.
func Migrate(conn ddl.Execer, compiler ddl.Compiler) error {
	return ddl.New(conn, compiler).Sync(&updates.SoftwareUpdateCheck{}, &updates.SoftwareUpdateApply{})
}
