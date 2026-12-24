package updates

import (
	"webtyp.com/schedule"
	"webtyp.com/time"
)

// supervised is what an UpdateService may also say: whether a selfupdate supervisor stands behind it. A development
// server has none, and a check every 5 minutes would only log «the update service does not answer» (C12).
type supervised interface{ Supervised() bool }

// Tasks declares the periodic update check for appkit to run on the server; none when the service says no supervisor
// stands behind it (development). «Check now» still answers ErrUpdateServiceDown there.
// Example: tasks := mod.Tasks()
func (m *Module) Tasks() []schedule.Task {
	if s, ok := m.service.(supervised); ok && !s.Supervised() {
		return nil
	}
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
