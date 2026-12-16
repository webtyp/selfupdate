package updates

import (
	"webtyp.com/crud"
	"webtyp.com/time"
)

// Create triggers an immediate check on the supervisor and records who requested it.
func (p *SoftwareUpdateCheck) Create(a crud.CurrentUser, tx crud.Tx, m *Module) (crud.RuleAnswer, error) {
	p.RequestedBy = a.UserID
	p.RequestedAt = time.NowNano()
	if err := m.service.CheckForUpdate(); err != nil {
		return crud.RuleAnswer{}, mapServiceErr(err)
	}
	return crud.ApplyAndPublish(), nil
}
