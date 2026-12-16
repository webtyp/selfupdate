package updates

import (
	"webtyp.com/schedule"
	"webtyp.com/time"
)

// Tasks declares the periodic update check for appkit to run on the server.
// Example: tasks := mod.Tasks()
func (m *Module) Tasks() []schedule.Task {
	return []schedule.Task{{Name: "check", When: schedule.Cron("*/5 * * * *"), Run: m.applyWhenNobodyIsSignedIn}}
}

func (m *Module) applyWhenNobodyIsSignedIn(_ time.Unix) error {
	if err := m.service.CheckForUpdate(); err != nil {
		return err
	}
	st, err := m.service.UpdateStatus()
	if err != nil {
		return err
	}
	if st.WaitingVersion != "" && m.signedInBrowserCount() == 0 {
		return m.service.ApplyUpdate()
	}
	return nil
}
